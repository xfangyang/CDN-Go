package data

import (
	"context"
	"errors"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	appViewer "cdn-go/pkg/entgo/viewer"
)

// PackageDeleteResources is the M6 transaction-local adapter for real site and
// Stream deletion. References enumerates by package ID, including any
// inconsistent owner for the caller to reject. It must query the supplied
// client and return every current binding. DeleteTx rechecks the exact binding
// and revision, and uses the resource's ordinary deletion and outbox path.
// M6 的新增、迁移和删除绑定都须加入库存围栏，并复核套餐当前可用性。
type PackageDeleteResources interface {
	ReferenceTables() []string
	References(ctx context.Context, client *ent.Client, packageID uint64) ([]biz.PackageDeleteReference, error)
	DeleteTx(ctx context.Context, tx *ent.Tx, ref biz.PackageDeleteReference, actor uint32) error
}

type PackageDeleteRepo struct {
	packages  *UserPackageRepo
	resources PackageDeleteResources
}

func NewPackageDeleteRepo(packages *UserPackageRepo, resources PackageDeleteResources) *PackageDeleteRepo {
	return &PackageDeleteRepo{packages: packages, resources: resources}
}

// Preview reads the package and its complete impact from one database snapshot.
// R-PKG-13：预览只读；确认阶段须在库存围栏下重新读取。
func (r *PackageDeleteRepo) Preview(ctx context.Context, id uint64, mode biz.PackageDeleteMode, actor uint32) (_ *biz.PackageDeletePreview, err error) {
	if !biz.ValidNodeID(id) || !mode.Valid() || actor == 0 {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	store := r.packages.dns.Nodes
	ctx = appViewer.NewSystemViewerContext(ctx)
	tx, err := store.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, tx.Rollback()) }()
	client := tx.Client()
	if store.driver == "postgres" {
		if _, err = client.ExecContext(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY"); err != nil {
			return nil, err
		}
	}
	pkg, err := readUserPackage(ctx, client, id, 0)
	if err != nil {
		return nil, err
	}
	if err = writableUserPackage(pkg, pkg.Revision); err != nil {
		return nil, err
	}
	impact, err := r.deletionImpact(ctx, client, pkg, mode)
	if err != nil {
		return nil, err
	}
	return biz.IssuePackageDeletePreview(r.packages.dns.Secrets, actor, impact)
}

func (r *PackageDeleteRepo) deletionImpact(ctx context.Context, client *ent.Client, pkg *ent.UserPackage, mode biz.PackageDeleteMode) (biz.PackageDeletePreview, error) {
	var covered []string
	if r.resources != nil {
		covered = r.resources.ReferenceTables()
	}
	if err := checkUnknownPackageDeleteReferences(ctx, client, r.packages.dns.Nodes.driver, covered); err != nil {
		return biz.PackageDeletePreview{}, err
	}
	result := biz.PackageDeletePreview{
		ID: pkg.ID, UserID: pkg.UserID, Revision: pkg.Revision, Mode: mode, Name: pkg.Name, CNAME: pkg.CnameFqdn,
	}
	if r.resources != nil {
		var err error
		result.Resources, err = r.resources.References(ctx, client, pkg.ID)
		if err != nil {
			return biz.PackageDeletePreview{}, err
		}
	}
	return result, nil
}
