package data

import (
	"context"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
)

// PackageLineReferences provides the real M5-01 protection and validation inputs.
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
	return roots, err
}

func (r *PackageLineReferences) PublishingRoots(ctx context.Context, c *ent.Client, _ uint64) ([]uint64, error) {
	// U-066: plans alone provide no publishable roots. A later snapshot
	// producer must supply targets before its first snapshot becomes active.
	return nil, r.checkKnownReferences(ctx, c)
}

func (r *PackageLineReferences) DeletionUsed(ctx context.Context, c *ent.Client, lineID uint64) (bool, error) {
	roots, err := r.Roots(ctx, c, lineID)
	return len(roots) != 0, err
}

func (*PackageLineReferences) KnownTables() []string {
	return []string{"cdn_package_group", "cdn_package_plan", "cdn_package_plan_assignment"}
}

func (r *PackageLineReferences) checkKnownReferences(ctx context.Context, c *ent.Client) error {
	return checkDNSFutureReferences(ctx, c, r.dns.Nodes.driver, r.dns.knownReferenceTables())
}
