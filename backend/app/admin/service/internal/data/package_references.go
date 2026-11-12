package data

import (
	"context"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
)

// PackageLineReferences keeps protection, validation and publication scopes separate.
type PackageLineReferences struct{ dns *DNSRepo }

func NewPackageLineReferences(dns *DNSRepo) *PackageLineReferences {
	return &PackageLineReferences{dns: dns}
}

func (r *PackageLineReferences) Roots(ctx context.Context, c *ent.Client, lineID uint64) ([]uint64, error) {
	if err := r.checkKnownReferences(ctx, c); err != nil {
		return nil, err
	}
	var roots []uint64
	err := c.PackagePlan.Query().Where(packageplan.Or(
		packageplan.LineGroupIDEQ(lineID), packageplan.BackupLineGroupIDEQ(lineID),
	)).Select(packageplan.FieldRootDomainID).Scan(ctx, &roots)
	if err != nil {
		return nil, err
	}
	var sold []uint64
	err = c.UserPackage.Query().Where(userpackage.Or(userpackage.LineGroupIDEQ(lineID), userpackage.BackupLineGroupIDEQ(lineID))).
		Select(userpackage.FieldRootDomainID).Scan(ctx, &sold)
	if err != nil {
		return nil, err
	}
	// R-PKG-20: the sold snapshot protects new bindings. A live change also
	// protects previous bindings until the old configuration can be retired.
	var previous []uint64
	err = c.PackageChange.Query().Where(packagechange.StatusNEQ(packagechange.StatusCOMPLETED),
		packagechange.Or(packagechange.OldLineGroupIDEQ(lineID), packagechange.OldBackupLineGroupIDEQ(lineID))).
		QueryUserPackage().Select(userpackage.FieldRootDomainID).Scan(ctx, &previous)
	return unionDNSIDs(unionDNSIDs(roots, sold), previous), err
}

func (r *PackageLineReferences) PublishingRoots(ctx context.Context, c *ent.Client, lineID uint64) ([]uint64, error) {
	if err := r.checkKnownReferences(ctx, c); err != nil {
		return nil, err
	}
	// U-066/R-PKG-06: real primary bindings publish, including expired snapshots.
	// A plan or a backup binding alone is a protection/validation reference.
	var roots []uint64
	err := c.UserPackage.Query().Where(userpackage.LineGroupIDEQ(lineID), userpackage.StatusNEQ(userpackage.StatusDELETED)).
		Select(userpackage.FieldRootDomainID).Scan(ctx, &roots)
	return unionDNSIDs(nil, roots), err
}

func (r *PackageLineReferences) DeletionUsed(ctx context.Context, c *ent.Client, lineID uint64) (bool, error) {
	roots, err := r.Roots(ctx, c, lineID)
	return len(roots) != 0, err
}

func (*PackageLineReferences) KnownTables() []string {
	return []string{
		"cdn_package_group", "cdn_package_plan", "cdn_package_plan_assignment", "cdn_user_package",
		// Billing records refer to the sold package, which owns its line and root references.
		"cdn_user_package_term", "cdn_package_usage_quota", "cdn_package_usage_adjustment", "cdn_package_usage_dirty",
		"cdn_package_change",
	}
}

func (r *PackageLineReferences) checkKnownReferences(ctx context.Context, c *ent.Client) error {
	return checkDNSFutureReferences(ctx, c, r.dns.Nodes.driver, r.dns.knownReferenceTables())
}
