package data

import (
	"context"
	"slices"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/balancetxn"
	"cdn-go/app/admin/service/internal/data/ent/order"
	"cdn-go/app/admin/service/internal/data/ent/paymentwallet"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"

	entsql "entgo.io/ent/dialect/sql"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
)

var financeIDFields = map[string]int{"id": 63, "user_id": 32, "operator_id": 32, "order_id": 63}

func prepareFinancePage(req *paging.PagingRequest, scope listquery.Scope, filter, project []string) (*paging.PagingRequest, error) {
	return listquery.Prepare(req, listquery.Policy{
		FilterFields: filter, SortFields: filter, ProjectFields: project, UnsignedFields: financeIDFields,
	}, scope)
}

type financeFilterEnum struct {
	prefix string
	values map[string]int32
}

var orderFilterEnums = map[string]financeFilterEnum{
	"type":           {"ORDER_TYPE_", pb.OrderType_value},
	"status":         {"ORDER_STATUS_", pb.OrderStatus_value},
	"payment_method": {"ORDER_PAYMENT_METHOD_", pb.OrderPaymentMethod_value},
}
var balanceFilterEnums = map[string]financeFilterEnum{
	"type": {"BALANCE_TXN_TYPE_", pb.BalanceTxnType_value},
}

// normalizeFinanceEnumFilters maps public enum names to their stored representation after whitelist validation.
func normalizeFinanceEnumFilters(expr *paging.FilterExpr, fields map[string]financeFilterEnum) error {
	for _, condition := range expr.GetConditions() {
		enum, ok := fields[condition.GetField()]
		if !ok {
			continue
		}
		switch condition.GetOp() {
		case paging.Operator_EQ, paging.Operator_NEQ, paging.Operator_IN, paging.Operator_NIN:
		default:
			return pb.ErrorFinanceErrorReasonInvalidRequest("枚举筛选只支持精确值")
		}
		if value, ok := condition.ValueOneof.(*paging.FilterCondition_Value); ok {
			normalized, err := enum.normalize(value.Value)
			if err != nil {
				return err
			}
			value.Value = normalized
		}
		for i, value := range condition.Values {
			normalized, err := enum.normalize(value)
			if err != nil {
				return err
			}
			condition.Values[i] = normalized
		}
	}
	for _, group := range expr.GetGroups() {
		if err := normalizeFinanceEnumFilters(group, fields); err != nil {
			return err
		}
	}
	return nil
}

func (e financeFilterEnum) normalize(value string) (string, error) {
	if e.values[value] == 0 {
		return "", pb.ErrorFinanceErrorReasonInvalidRequest("枚举筛选值无效")
	}
	return strings.TrimPrefix(value, e.prefix), nil
}

func walletRows(ctx context.Context, client *ent.Client, q *paging.PagingRequest, enabledOnly bool) ([]*ent.PaymentWallet, uint64, error) {
	query := client.PaymentWallet.Query()
	if enabledOnly {
		query.Where(paymentwallet.EnabledEQ(true))
	}
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(paymentwallet.ByID())
	}
	q.FieldMask = nil
	repo := crud.NewRepository[ent.PaymentWalletQuery, ent.PaymentWalletSelect, ent.PaymentWalletCreate, ent.PaymentWalletCreateBulk,
		ent.PaymentWalletUpdate, ent.PaymentWalletUpdateOne, ent.PaymentWalletDelete, predicate.PaymentWallet, pb.PaymentWallet, ent.PaymentWallet](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	if err != nil {
		return nil, 0, err
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	return rows, uint64(total), err
}

func (r *FinanceRepo) ListWallets(ctx context.Context, req *paging.PagingRequest) (*pb.ListPaymentWalletsResponse, error) {
	fields := []string{"id", "name", "currency", "network", "address", "enabled", "created_at", "updated_at"}
	q, err := prepareFinancePage(req, listquery.Scope{Portal: "admin"}, fields, paymentwallet.Columns)
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	rows, total, err := walletRows(ctx, r.client, q, false)
	if err != nil {
		return nil, err
	}
	out := &pb.ListPaymentWalletsResponse{Total: total}
	for _, row := range rows {
		item := paymentWalletDTO(row)
		applyDTOFieldMask(item, mask)
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// ListPaymentDestinations lists shared, enabled receiving addresses (R-FIN-02).
func (r *FinanceRepo) ListPaymentDestinations(ctx context.Context, req *paging.PagingRequest) (*pb.ListPaymentDestinationsResponse, error) {
	// This shared catalog has no user_id. Apply customer pagination limits without adding a nonexistent owner column.
	if req == nil || req.GetNoPaging() || req.Offset != nil || req.Limit != nil || req.Token != nil {
		return nil, pb.ErrorFinanceErrorReasonInvalidRequest("钱包列表须分页")
	}
	fields := []string{"id", "name", "currency", "network", "address"}
	q, err := prepareFinancePage(req, listquery.Scope{Portal: "admin"}, fields, fields)
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	rows, total, err := walletRows(ctx, r.client, q, true)
	if err != nil {
		return nil, err
	}
	out := &pb.ListPaymentDestinationsResponse{Total: total}
	for _, row := range rows {
		item := paymentDestination(row)
		applyDTOFieldMask(item, mask)
		out.Items = append(out.Items, item)
	}
	return out, nil
}

var orderFields = []string{"id", "order_no", "type", "status", "payment_method", "created_at", "paid_at"}
var customerOrderProjection = []string{"id", "order_no", "type", "status", "payment_method", "original_amount", "discount_amount", "payable_amount", "currency",
	"wallet", "tx_hash", "received_amount", "rejection_reason", "paid_at", "reviewed_at", "created_at", "updated_at"}

func (r *FinanceRepo) listOrderRows(ctx context.Context, req *paging.PagingRequest, scope listquery.Scope, project []string) ([]*ent.Order, uint64, *paging.PagingRequest, error) {
	fields := orderFields
	if scope.Portal == "admin" {
		fields = append(slices.Clone(fields), "user_id", "remark")
	}
	q, err := prepareFinancePage(req, scope, fields, project)
	if err != nil {
		return nil, 0, nil, err
	}
	if err = normalizeFinanceEnumFilters(q.GetFilterExpr(), orderFilterEnums); err != nil {
		return nil, 0, nil, err
	}
	query := r.client.Order.Query()
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(order.ByID(entsql.OrderDesc()))
	}
	mask := q.FieldMask
	q.FieldMask = nil
	repo := crud.NewRepository[ent.OrderQuery, ent.OrderSelect, ent.OrderCreate, ent.OrderCreateBulk,
		ent.OrderUpdate, ent.OrderUpdateOne, ent.OrderDelete, predicate.Order, pb.Order, ent.Order](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	q.FieldMask = mask
	if err != nil {
		return nil, 0, nil, err
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, 0, nil, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	return rows, uint64(total), q, err
}

func (r *FinanceRepo) ListOrders(ctx context.Context, req *paging.PagingRequest) (*pb.ListAdminOrdersResponse, error) {
	rows, total, q, err := r.listOrderRows(ctx, req, listquery.Scope{Portal: "admin"}, []string{"order", "user_id", "reviewed_by", "review_note", "remark", "snapshot_json"})
	if err != nil {
		return nil, err
	}
	out := &pb.ListAdminOrdersResponse{Total: total}
	for _, row := range rows {
		item, err := adminOrderDTO(row)
		if err != nil {
			return nil, err
		}
		applyDTOFieldMask(item, q.FieldMask)
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (r *FinanceRepo) ListOwnOrders(ctx context.Context, owner uint32, req *paging.PagingRequest) (*pb.ListOrdersResponse, error) {
	rows, total, q, err := r.listOrderRows(ctx, req, listquery.Scope{Portal: "user", UserID: uint64(owner)}, customerOrderProjection)
	if err != nil {
		return nil, err
	}
	out := &pb.ListOrdersResponse{Total: total}
	for _, row := range rows {
		item, err := orderDTO(row)
		if err != nil {
			return nil, err
		}
		applyDTOFieldMask(item, q.FieldMask)
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (r *FinanceRepo) listBalanceRows(ctx context.Context, req *paging.PagingRequest, scope listquery.Scope, project []string) ([]*ent.BalanceTxn, uint64, *paging.PagingRequest, error) {
	fields := []string{"id", "order_id", "type", "created_at"}
	if scope.Portal == "admin" {
		fields = append(fields, "user_id", "operator_id", "remark")
	}
	q, err := prepareFinancePage(req, scope, fields, project)
	if err != nil {
		return nil, 0, nil, err
	}
	if err = normalizeFinanceEnumFilters(q.GetFilterExpr(), balanceFilterEnums); err != nil {
		return nil, 0, nil, err
	}
	query := r.client.BalanceTxn.Query()
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(balancetxn.ByID(entsql.OrderDesc()))
	}
	mask := q.FieldMask
	q.FieldMask = nil
	repo := crud.NewRepository[ent.BalanceTxnQuery, ent.BalanceTxnSelect, ent.BalanceTxnCreate, ent.BalanceTxnCreateBulk,
		ent.BalanceTxnUpdate, ent.BalanceTxnUpdateOne, ent.BalanceTxnDelete, predicate.BalanceTxn, pb.BalanceTxn, ent.BalanceTxn](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	q.FieldMask = mask
	if err != nil {
		return nil, 0, nil, err
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, 0, nil, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	return rows, uint64(total), q, err
}

func (r *FinanceRepo) ListBalanceTxns(ctx context.Context, req *paging.PagingRequest) (*pb.ListAdminBalanceTxnsResponse, error) {
	rows, total, q, err := r.listBalanceRows(ctx, req, listquery.Scope{Portal: "admin"}, []string{"transaction", "user_id", "operator_id", "remark"})
	if err != nil {
		return nil, err
	}
	out := &pb.ListAdminBalanceTxnsResponse{Total: total}
	for _, row := range rows {
		item := adminBalanceTxnDTO(row)
		applyDTOFieldMask(item, q.FieldMask)
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (r *FinanceRepo) ListOwnBalanceTxns(ctx context.Context, owner uint32, req *paging.PagingRequest) (*pb.ListBalanceTxnsResponse, error) {
	rows, total, q, err := r.listBalanceRows(ctx, req, listquery.Scope{Portal: "user", UserID: uint64(owner)}, []string{"id", "order_id", "type", "amount", "created_at"})
	if err != nil {
		return nil, err
	}
	out := &pb.ListBalanceTxnsResponse{Total: total}
	for _, row := range rows {
		item := balanceTxnDTO(row)
		applyDTOFieldMask(item, q.FieldMask)
		out.Items = append(out.Items, item)
	}
	return out, nil
}
