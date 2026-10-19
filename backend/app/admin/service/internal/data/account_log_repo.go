package data

import (
	audit "cdn-go/api/gen/go/audit/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/loginauditlog"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/user"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	"context"
	"github.com/go-kratos/kratos/v2/transport"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"google.golang.org/protobuf/types/known/timestamppb"
	"strings"
)

// Login attempts can name an existing identity; never infer ownership from an unsigned JWT.
func (r *LoginAuditLogRepo) ResolveAttemptOwner(ctx context.Context, d *audit.LoginAuditLog) error {
	if d.GetUserId() != 0 || d.GetUsername() == "" {
		return nil
	}
	tr, ok := transport.FromServerContext(ctx)
	if !ok {
		return nil
	}
	kind := "ADMIN"
	if strings.HasPrefix(tr.Operation(), "/cdn.user.") {
		kind = "CUSTOMER"
	}
	identifier := d.GetUsername()
	q := r.entClient.Client().User.Query().Where(user.TenantIDEQ(0), user.UserTypeEQ(kind), user.Or(user.UsernameEQ(identifier), user.EmailEQ(strings.ToLower(identifier))))
	rows, err := q.All(ctx)
	if err != nil {
		return err
	}
	if len(rows) == 1 {
		d.UserId = &rows[0].ID
	}
	return nil
}
func accountLoginDTO(row *ent.LoginAuditLog) *pb.AccountLog {
	d := &pb.AccountLog{Id: row.ID, IpAddress: valueOrEmpty(row.IPAddress), Reason: biz.SafeLogReason(valueOrEmpty(row.FailureReason)), MfaStatus: valueOrEmpty(row.MfaStatus)}
	if row.ActionType != nil {
		d.Action = string(*row.ActionType)
	}
	if row.Status != nil {
		d.Success = *row.Status == loginauditlog.StatusSuccess
		if *row.Status == loginauditlog.StatusPartial {
			d.Reason = "AUTHENTICATION_INCOMPLETE"
		}
	}
	if row.CreatedAt != nil {
		d.CreatedAt = timestamppb.New(*row.CreatedAt)
	}
	return d
}
func accountOperationDTO(row *ent.OperationAuditLog) *pb.AccountLog {
	d := &pb.AccountLog{Id: row.ID, IpAddress: valueOrEmpty(row.IPAddress), ResourceType: valueOrEmpty(row.ResourceType), ResourceId: valueOrEmpty(row.ResourceID), Reason: biz.SafeLogReason(valueOrEmpty(row.FailureReason))}
	if row.Action != nil {
		d.Action = string(*row.Action)
	}
	if row.Success != nil {
		d.Success = *row.Success
	}
	if row.CreatedAt != nil {
		d.CreatedAt = timestamppb.New(*row.CreatedAt)
	}
	return d
}
func valueOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
func (r *SystemRepo) GetAccountLog(ctx context.Context, uid, id uint32, login bool) (*pb.AccountLog, error) {
	if uid == 0 {
		return nil, biz.CustomerError("FORBIDDEN")
	}
	// Log tables have user_id, not created_by. Never apply the upstream organization data scope.
	// Ownership is the mandatory SQL predicate below, independent of query/field masks.
	ctx = appViewer.NewSystemViewerContext(ctx)
	if login {
		row, err := r.client.LoginAuditLog.Query().Where(loginauditlog.IDEQ(id), loginauditlog.UserIDEQ(uid), loginauditlog.TenantIDEQ(0)).Only(ctx)
		if ent.IsNotFound(err) {
			return nil, biz.CustomerError("NOT_FOUND")
		}
		if err != nil {
			return nil, err
		}
		return accountLoginDTO(row), nil
	}
	row, err := r.client.OperationAuditLog.Query().Where(operationauditlog.IDEQ(id), operationauditlog.UserIDEQ(uid), operationauditlog.TenantIDEQ(0)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.CustomerError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	return accountOperationDTO(row), nil
}
func (r *SystemRepo) ListAccountLogs(ctx context.Context, uid uint32, req *paging.PagingRequest, login bool) (*pb.ListAccountLogsResponse, error) {
	if uid == 0 {
		return nil, biz.CustomerError("FORBIDDEN")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "created_at", "ip_address"}
	if login {
		fields = append(fields, "action_type", "status")
	} else {
		fields = append(fields, "action", "success", "resource_type", "resource_id")
	}
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: []string{"id", "created_at"}, UnsignedFields: map[string]int{"id": 32}}, listquery.Scope{Portal: "user", UserID: uint64(uid)})
	if err != nil {
		return nil, err
	}
	result := &pb.ListAccountLogsResponse{Items: []*pb.AccountLog{}}
	if login {
		repo := crud.NewRepository[ent.LoginAuditLogQuery, ent.LoginAuditLogSelect, ent.LoginAuditLogCreate, ent.LoginAuditLogCreateBulk, ent.LoginAuditLogUpdate, ent.LoginAuditLogUpdateOne, ent.LoginAuditLogDelete, predicate.LoginAuditLog, pb.AccountLog, ent.LoginAuditLog](systemMapper[pb.AccountLog, ent.LoginAuditLog]())
		q := r.client.LoginAuditLog.Query().Where(loginauditlog.UserIDEQ(uid), loginauditlog.TenantIDEQ(0)).Order(ent.Desc(loginauditlog.FieldID))
		ret, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
		if e != nil {
			return nil, e
		}
		result.Total = ret.Total
		for _, d := range ret.Items {
			item, e := r.GetAccountLog(ctx, uid, d.Id, true)
			if e != nil {
				return nil, e
			}
			result.Items = append(result.Items, item)
		}
	} else {
		repo := crud.NewRepository[ent.OperationAuditLogQuery, ent.OperationAuditLogSelect, ent.OperationAuditLogCreate, ent.OperationAuditLogCreateBulk, ent.OperationAuditLogUpdate, ent.OperationAuditLogUpdateOne, ent.OperationAuditLogDelete, predicate.OperationAuditLog, pb.AccountLog, ent.OperationAuditLog](systemMapper[pb.AccountLog, ent.OperationAuditLog]())
		q := r.client.OperationAuditLog.Query().Where(operationauditlog.UserIDEQ(uid), operationauditlog.TenantIDEQ(0)).Order(ent.Desc(operationauditlog.FieldID))
		ret, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
		if e != nil {
			return nil, e
		}
		result.Total = ret.Total
		for _, d := range ret.Items {
			item, e := r.GetAccountLog(ctx, uid, d.Id, false)
			if e != nil {
				return nil, e
			}
			result.Items = append(result.Items, item)
		}
	}
	return result, nil
}
