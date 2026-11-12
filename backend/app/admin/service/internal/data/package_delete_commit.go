package data

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
)

type packageDeleteAudit struct {
	Action    string                       `json:"action"`
	ActorID   uint32                       `json:"actor_id"`
	At        time.Time                    `json:"at"`
	Mode      biz.PackageDeleteMode        `json:"mode"`
	Revision  uint64                       `json:"revision"`
	Resources []biz.PackageDeleteReference `json:"resources"`
}

// Delete rechecks the confirmed impact under the inventory and sold-package
// row locks. R-PKG-13 / U-086：级联删除、删除时间及清理意图同事务提交。
func (r *PackageDeleteRepo) Delete(ctx context.Context, req biz.PackageDeleteRequest, actor uint32) (*pb.AdminUserPackage, error) {
	if !biz.ValidNodeID(req.ID) || !biz.ValidNodeID(req.Revision) || !req.Mode.Valid() || actor == 0 {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	var result *pb.AdminUserPackage
	err := r.packages.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		pkg, err := r.packages.lockPackageUsageRow(ctx, tx, req.ID)
		if ent.IsNotFound(err) {
			return biz.UserPackageError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = writableUserPackage(pkg, pkg.Revision); err != nil {
			return err
		}
		if pkg.Revision != req.Revision {
			return biz.PackageDeleteError(biz.PackageDeleteReasonPreviewChanged)
		}
		impact, err := r.deletionImpact(ctx, tx.Client(), pkg, req.Mode)
		if err != nil {
			return err
		}
		if err = biz.VerifyPackageDeleteConfirmation(r.packages.dns.Secrets, actor, impact, req.Confirmation); err != nil {
			return err
		}
		if r.packages.dns.Secrets == nil {
			return biz.DNSError("KEYRING_REQUIRED")
		}
		refs := slices.Clone(impact.Resources)
		for _, ref := range refs {
			if err = r.resources.DeleteTx(ctx, tx, ref, actor); err != nil {
				return err
			}
		}
		if len(refs) > 0 {
			remaining, err := r.deletionImpact(ctx, tx.Client(), pkg, req.Mode)
			if err != nil {
				return err
			}
			if len(remaining.Resources) != 0 {
				return biz.PackageDeleteError(biz.PackageDeleteReasonPreviewChanged)
			}
		}

		now := r.packages.packageUsageTime()
		audit, err := appendPackageDeleteAudit(pkg.AdminActionsJSON, packageDeleteAudit{
			Action: "DELETE", ActorID: actor, At: now, Mode: req.Mode, Revision: pkg.Revision, Resources: refs,
		})
		if err != nil {
			return err
		}
		next, err := tx.UserPackage.UpdateOne(pkg).SetStatus(userpackage.StatusDELETED).
			SetDeletedAt(now).AddRevision(1).AddDNSEpoch(1).SetAdminActionsJSON(audit).Save(ctx)
		if err != nil {
			return err
		}
		if err = r.packages.cancelPackageSwitchTx(ctx, tx, next, now); err != nil {
			return err
		}
		if err = r.packages.recordConfig(ctx, tx, next, "PACKAGE_DELETED"); err != nil {
			return err
		}
		if err = r.packages.queueDNS(ctx, tx, next, packageDNSCleanup, now); err != nil {
			return err
		}
		result, err = r.packages.adminPackageDTO(ctx, tx.Client(), next)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func appendPackageDeleteAudit(existing json.RawMessage, deletion packageDeleteAudit) (json.RawMessage, error) {
	var actions []json.RawMessage
	if err := json.Unmarshal(existing, &actions); err != nil {
		return nil, err
	}
	audit, err := json.Marshal(deletion)
	if err != nil {
		return nil, err
	}
	return json.Marshal(append(actions, audit))
}
