package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	"github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"math"
	"time"
)

type LicenseAdminTx interface {
	License() *pb.License
	Save(context.Context) error
	Release(context.Context, time.Time) error
	Audit(context.Context, uint64, string, string, *pb.License) error
}
type LicenseAdminRepository interface {
	CreateLicense(context.Context, uint64, uint64, uint64) (*pb.License, error)
	WithLicense(context.Context, uint64, func(LicenseAdminTx) error) error
}
type LicenseAdmin struct {
	repo LicenseAdminRepository
	now  func() time.Time
}

func NewLicenseAdmin(r LicenseAdminRepository, now func() time.Time) *LicenseAdmin {
	return &LicenseAdmin{r, now}
}
func AdminError(reason string) error {
	code := 400
	switch reason {
	case "LICENSE_STATE_INVALID", "CONFLICT_REVISION", "BINDING_CONFLICT", "TEMPLATE_DISABLED", "RESOURCE_CONFLICT", "BINDING_CHANGE_NOOP":
		code = 409
	case "NOT_FOUND":
		code = 404
	case "FORBIDDEN":
		code = 403
	case "UNAUTHENTICATED", "INVALID_CAPTCHA":
		code = 401
	case "LOGIN_RATE_LIMITED", "BINDING_CHANGE_LIMIT":
		code = 429
	case "UNAVAILABLE":
		code = 503
	}
	if _, ok := pb.AdminErrorReason_value["ADMIN_ERROR_REASON_"+reason]; !ok {
		return errors.InternalServer("LICENSE_INTERNAL", "内部错误")
	}
	return errors.New(code, reason, "操作未通过校验")
}

// U-015：吊销是终态；解绑只释放占用，不恢复授权。 / Revocation is terminal; unbinding only releases occupancy.
func ValidateLicenseAction(status pb.LicenseStatus, action string) error {
	active := status == pb.LicenseStatus_LICENSE_STATUS_ACTIVE
	suspended := status == pb.LicenseStatus_LICENSE_STATUS_SUSPENDED
	if action == "unbind" && (active || suspended || status == pb.LicenseStatus_LICENSE_STATUS_REVOKED) {
		return nil
	}
	if (action == "suspend" && active) || (action == "resume" && suspended) || ((action == "revoke" || action == "extend" || action == "node-limit") && (active || suspended)) {
		return nil
	}
	return AdminError("LICENSE_STATE_INVALID")
}
func (c *LicenseAdmin) Create(ctx context.Context, actor uint64, r *pb.CreateLicenseRequest) (*pb.License, error) {
	if r == nil || r.Data == nil || actor == 0 || r.Data.CustomerId == 0 || r.Data.TemplateId == 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	// Only server-side template snapshots determine entitlements. / 请求不能覆盖模板权益。
	d := r.Data
	if d.Id != 0 || d.Revision != 0 || d.Status != 0 || d.DurationDays != 0 || d.NodeLimit != 0 || d.GraceDays != 0 || d.OfflineLeaseHours != 0 || len(d.Features) != 0 || d.ValidFrom != nil || d.ExpiresAt != nil || d.Bound || d.BindingGeneration != 0 || d.DeploymentId != "" || d.BoundIp != "" || d.CreatedAt != nil || d.UpdatedAt != nil {
		return nil, AdminError("INVALID_REQUEST")
	}
	return c.repo.CreateLicense(ctx, actor, d.CustomerId, d.TemplateId)
}
func (c *LicenseAdmin) Action(ctx context.Context, actor uint64, action string, r *pb.LicenseActionRequest) (*pb.License, error) {
	if r == nil || r.Id == 0 || actor == 0 || r.Revision == 0 || len(r.Reason) > 1000 || r.Reason == "" {
		return nil, AdminError("INVALID_REQUEST")
	}
	if (action == "extend" && r.Days <= 0) || (action != "extend" && r.Days != 0) || (action == "node-limit" && r.NodeLimit <= 0) || (action != "node-limit" && r.NodeLimit != 0) {
		return nil, AdminError("INVALID_REQUEST")
	}
	var result *pb.License
	err := c.repo.WithLicense(ctx, r.Id, func(tx LicenseAdminTx) error {
		l := tx.License()
		if err := ValidateLicenseAction(l.Status, action); err != nil {
			return err
		}
		if l.Revision != r.Revision {
			return AdminError("CONFLICT_REVISION")
		}
		before := proto.Clone(l).(*pb.License)
		now := c.now().UTC().Truncate(time.Second)
		switch action {
		case "suspend":
			l.Status = pb.LicenseStatus_LICENSE_STATUS_SUSPENDED
		case "resume":
			l.Status = pb.LicenseStatus_LICENSE_STATUS_ACTIVE
		case "revoke":
			l.Status = pb.LicenseStatus_LICENSE_STATUS_REVOKED
		case "node-limit":
			l.NodeLimit = r.NodeLimit
		case "extend":
			if l.ExpiresAt == nil {
				if int64(l.DurationDays)+int64(r.Days) > math.MaxInt32 {
					return AdminError("INVALID_REQUEST")
				}
				l.DurationDays += r.Days
			} else {
				base := l.ExpiresAt.AsTime()
				if now.After(base) {
					base = now
				}
				end := base.AddDate(0, 0, int(r.Days))
				if end.Year() > 9999 {
					return AdminError("INVALID_REQUEST")
				}
				l.ExpiresAt = timestamppb.New(end)
			}
		case "unbind":
			if !l.Bound || l.BindingGeneration >= math.MaxInt64 {
				return AdminError("BINDING_CONFLICT")
			}
			if err := tx.Release(ctx, now); err != nil {
				return err
			}
			l.BindingGeneration++
			l.Bound = false
			l.DeploymentId = ""
			l.BoundIp = ""
		}
		l.Revision++
		if err := tx.Save(ctx); err != nil {
			return err
		}
		if err := tx.Audit(ctx, actor, action, r.Reason, before); err != nil {
			return err
		}
		result = proto.Clone(l).(*pb.License)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
