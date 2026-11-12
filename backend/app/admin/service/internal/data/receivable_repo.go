package data

import (
	"context"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/receivable"
	"cdn-go/pkg/listquery"

	entsql "entgo.io/ent/dialect/sql"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type ReceivableRepo struct {
	client *ent.Client
	now    func() time.Time
}

func NewReceivableRepo(client *ent.Client) *ReceivableRepo {
	return &ReceivableRepo{client: client, now: time.Now}
}

func receivableDTO(row *ent.Receivable) *pb.Receivable {
	item := &pb.Receivable{
		Id: row.ID, UserId: row.UserID, Amount: row.Amount.Decimal().StringFixed(6),
		DueAt: timestamppb.New(row.DueAt), CreatedAt: timestamppb.New(row.CreatedAt),
		Source: string(row.Source), Remark: row.Remark, CreatedBy: row.CreatedBy,
	}
	if row.SettledAt != nil {
		item.SettledAt = timestamppb.New(*row.SettledAt)
		item.SettledBy = *row.SettledBy
		item.SettlementNote = *row.SettlementNote
	}
	return item
}

// List returns receivable history for the authorized admin caller. / U-079：管理端独立查询应收记录。
func (r *ReceivableRepo) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListReceivablesResponse, error) {
	fields := []string{"id", "user_id", "due_at", "created_at", "settled_at", "remark"}
	projection := []string{"id", "user_id", "amount", "due_at", "created_at", "settled_at",
		"source", "remark", "created_by", "settled_by", "settlement_note"}
	q, err := prepareFinancePage(req, listquery.Scope{Portal: "admin"}, fields, projection)
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.client.Receivable.Query()
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(receivable.ByID(entsql.OrderDesc()))
	}
	repo := crud.NewRepository[ent.ReceivableQuery, ent.ReceivableSelect, ent.ReceivableCreate, ent.ReceivableCreateBulk,
		ent.ReceivableUpdate, ent.ReceivableUpdateOne, ent.ReceivableDelete, predicate.Receivable, pb.Receivable, ent.Receivable](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	if err != nil {
		return nil, err
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.Receivable, 0, len(rows))
	for _, row := range rows {
		item := receivableDTO(row)
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListReceivablesResponse{Items: items, Total: uint64(total)}, nil
}

// CreateTx records a manual receivable and its audit in the caller's licensed
// admin transaction. / U-079：应收登记与审计同事务，独立于订单及余额流水。
func (r *ReceivableRepo) CreateTx(ctx context.Context, tx *ent.Tx, req *pb.CreateReceivableRequest, actor uint32) (*pb.Receivable, error) {
	if tx == nil || req == nil || actor == 0 {
		return nil, pb.ErrorFinanceErrorReasonInvalidRequest("应收登记或操作者无效")
	}
	amount, err := biz.FinanceAmount(req.GetAmount(), false)
	if err != nil {
		return nil, err
	}
	dueAt, err := biz.ReceivableDueAt(req.GetDueAt())
	if err != nil {
		return nil, err
	}
	// Preserve the deadline at PostgreSQL precision without shortening the grace period.
	dueAt = postgresTimeCeiling(dueAt)
	if err = timestamppb.New(dueAt).CheckValid(); err != nil {
		return nil, pb.ErrorFinanceErrorReasonInvalidRequest("应收到期时间超出支持范围").WithCause(err)
	}
	remark, err := biz.ReceivableNote(req.GetRemark(), false)
	if err != nil {
		return nil, err
	}
	if err = lockFinanceAccount(ctx, tx, req.GetUserId()); err != nil {
		return nil, err
	}
	now := r.now().UTC().Truncate(time.Microsecond)
	row, err := tx.Receivable.Create().SetUserID(req.GetUserId()).SetAmount(amount).SetDueAt(dueAt).
		SetSource(receivable.SourceMANUAL).SetRemark(remark).SetCreatedBy(actor).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return nil, err
	}
	dto := receivableDTO(row)
	event := financeAudit{Event: "RECEIVABLE_CREATE", UserID: row.UserID, Amount: dto.Amount}
	if err = persistFinanceAudit(ctx, tx, actor, "cdn_receivable", row.ID, operationauditlog.ActionCreate, now, event); err != nil {
		return nil, err
	}
	return dto, nil
}

// SettleTx serializes settlement in the caller's licensed READ COMMITTED admin
// transaction. A repeated settlement returns the original confirmation. / U-079：重复结清保留首次确认。
func (r *ReceivableRepo) SettleTx(ctx context.Context, tx *ent.Tx, req *pb.SettleReceivableRequest, actor uint32) (*pb.Receivable, error) {
	if tx == nil || req == nil || actor == 0 {
		return nil, pb.ErrorFinanceErrorReasonInvalidRequest("应收结清或操作者无效")
	}
	if !biz.ValidNodeID(req.GetId()) {
		return nil, pb.ErrorFinanceErrorReasonNotFound("应收款不存在")
	}
	note, err := biz.ReceivableNote(req.GetSettlementNote(), true)
	if err != nil {
		return nil, err
	}
	row, err := tx.Receivable.Query().Where(receivable.IDEQ(req.GetId())).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, pb.ErrorFinanceErrorReasonNotFound("应收款不存在")
	}
	if err != nil {
		return nil, err
	}
	if row.SettledAt != nil {
		return receivableDTO(row), nil
	}
	now := r.now().UTC().Truncate(time.Microsecond)
	row, err = tx.Receivable.UpdateOne(row).SetSettledAt(now).SetSettledBy(actor).SetSettlementNote(note).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return nil, err
	}
	dto := receivableDTO(row)
	event := financeAudit{Event: "RECEIVABLE_SETTLE", UserID: row.UserID, Amount: dto.Amount}
	if err = persistFinanceAudit(ctx, tx, actor, "cdn_receivable", row.ID, operationauditlog.ActionUpdate, now, event); err != nil {
		return nil, err
	}
	return dto, nil
}
