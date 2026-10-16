package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/activationcode"
	"cdn-go/app/license/service/internal/data/ent/binding"
	"cdn-go/app/license/service/internal/data/ent/changelog"
	"cdn-go/app/license/service/internal/data/ent/downloadtoken"
	"cdn-go/app/license/service/internal/data/ent/license"
	"context"
	"google.golang.org/protobuf/types/known/timestamppb"
	"strconv"
	"time"
)

type AdminRepo struct{ data *Data }

func NewAdminRepo(d *Data) *AdminRepo { return &AdminRepo{data: d} }
func licenseDTO(l *ent.License) *pb.License {
	d := &pb.License{Id: l.ID, Revision: l.Revision, CustomerId: l.CustomerID, TemplateId: l.TemplateID, Status: pb.LicenseStatus(pb.LicenseStatus_value["LICENSE_STATUS_"+string(l.Status)]), DurationDays: l.DurationDays, NodeLimit: l.NodeLimit, GraceDays: l.GraceDays, OfflineLeaseHours: l.OfflineLeaseHours, Features: l.Features, BindingGeneration: l.BindingGeneration, CreatedAt: timestamppb.New(l.CreatedAt), UpdatedAt: timestamppb.New(l.UpdatedAt)}
	if l.ValidFrom != nil {
		d.ValidFrom = timestamppb.New(*l.ValidFrom)
	}
	if l.ExpiresAt != nil {
		d.ExpiresAt = timestamppb.New(*l.ExpiresAt)
	}
	return d
}
func fillBinding(ctx context.Context, c *ent.Client, d *pb.License) error {
	b, err := c.Binding.Query().Where(binding.LicenseIDEQ(d.Id), binding.ReleasedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	d.Bound = true
	d.DeploymentId = b.DeploymentID
	d.BoundIp = b.BoundIP
	return nil
}
func (r *AdminRepo) CreateLicense(ctx context.Context, actor, customer, template uint64) (result *pb.License, err error) {
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		if _, err := tx.Customer.Get(ctx, customer); err != nil {
			return readError(err)
		}
		t, err := tx.Template.Get(ctx, template)
		if err != nil {
			return readError(err)
		}
		if !t.Enabled {
			return biz.AdminError("TEMPLATE_DISABLED")
		}
		l, err := tx.License.Create().SetCustomerID(customer).SetTemplateID(template).SetDurationDays(t.DurationDays).SetNodeLimit(t.NodeLimit).SetGraceDays(t.GraceDays).SetOfflineLeaseHours(t.OfflineLeaseHours).SetFeatures(t.Features).Save(ctx)
		if err != nil {
			return err
		}
		result = licenseDTO(l)
		return audit(ctx, tx, actor, "license:create", "", l.ID, customer, map[string]string{"template_id": strconv.FormatUint(template, 10)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func (r *AdminRepo) WithLicense(ctx context.Context, id uint64, work func(biz.LicenseAdminTx) error) error {
	return r.transaction(ctx, func(tx *ent.Tx) error {
		l, err := tx.License.Query().Where(license.IDEQ(id)).ForUpdate().Only(ctx)
		if err != nil {
			return readError(err)
		}
		dto := licenseDTO(l)
		if err = fillBinding(ctx, tx.Client(), dto); err != nil {
			return err
		}
		return work(&licenseAdminTx{tx: tx, l: dto})
	})
}

type licenseAdminTx struct {
	tx *ent.Tx
	l  *pb.License
}

func (t *licenseAdminTx) License() *pb.License { return t.l }
func (t *licenseAdminTx) Save(ctx context.Context) error {
	l := t.l
	u := t.tx.License.UpdateOneID(l.Id).SetStatus(license.Status(l.Status.String()[len("LICENSE_STATUS_"):])).SetDurationDays(l.DurationDays).SetNodeLimit(l.NodeLimit).SetBindingGeneration(l.BindingGeneration).SetRevision(l.Revision)
	if l.ExpiresAt != nil {
		u.SetExpiresAt(l.ExpiresAt.AsTime())
	}
	row, err := u.Save(ctx)
	if err == nil {
		l.UpdatedAt = timestamppb.New(row.UpdatedAt)
		// U-010：暂停撤销旧令牌，恢复不能复活；与状态和审计共用事务。 / Resuming never revives an old download token.
		if l.Status == pb.LicenseStatus_LICENSE_STATUS_SUSPENDED || l.Status == pb.LicenseStatus_LICENSE_STATUS_REVOKED {
			return t.tx.DownloadToken.Update().Where(downloadtoken.HasActivationCodeWith(activationcode.LicenseIDEQ(l.Id)), downloadtoken.RevokedAtIsNil()).SetRevokedAt(row.UpdatedAt).Exec(ctx)
		}
	}
	return err
}
func (t *licenseAdminTx) Release(ctx context.Context, now time.Time) error {
	count, err := t.tx.Binding.Update().Where(binding.LicenseIDEQ(t.l.Id), binding.ReleasedAtIsNil()).SetReleasedAt(now).ClearCredentialCiphertext().ClearPendingIP().Save(ctx)
	if err != nil {
		return err
	}
	if count != 1 {
		return biz.AdminError("BINDING_CONFLICT")
	}
	return t.tx.ActivationCode.Update().Where(activationcode.LicenseIDEQ(t.l.Id), activationcode.ConsumedAtIsNil(), activationcode.RevokedAtIsNil()).SetRevokedAt(now).Exec(ctx)
}
func (t *licenseAdminTx) Audit(ctx context.Context, actor uint64, action, reason string, before *pb.License) error {
	return audit(ctx, t.tx, actor, "license:"+action, reason, t.l.Id, t.l.CustomerId, map[string]string{"before_status": before.Status.String(), "after_status": t.l.Status.String(), "before_node_limit": strconv.Itoa(int(before.NodeLimit)), "after_node_limit": strconv.Itoa(int(t.l.NodeLimit)), "before_generation": strconv.FormatUint(before.BindingGeneration, 10), "after_generation": strconv.FormatUint(t.l.BindingGeneration, 10)})
}
func audit(ctx context.Context, tx *ent.Tx, actor uint64, action, reason string, licenseID, customerID uint64, details map[string]string) error {
	q := tx.ChangeLog.Create().SetActorKind(changelog.ActorKindSELLER).SetActorID(actor).SetAction(action).SetReason(reason).SetDetails(details)
	if licenseID != 0 {
		q.SetLicenseID(licenseID)
	}
	if customerID != 0 {
		q.SetCustomerID(customerID)
	}
	return q.Exec(ctx)
}
func readError(err error) error {
	if ent.IsNotFound(err) {
		return biz.AdminError("NOT_FOUND")
	}
	return err
}
