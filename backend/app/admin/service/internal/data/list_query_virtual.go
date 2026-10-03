package data

import (
	"context"
	"strconv"

	"github.com/go-kratos/kratos/v2/errors"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entFilter "github.com/tx7do/go-crud/entgo/filter"

	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
)

// 逐条件替换虚拟字段，保留原有逻辑分组。 / Rewrite each virtual field without discarding logical groups.
func rewriteListConditions(expr *paginationV1.FilterExpr, rewrite func(*paginationV1.FilterCondition) error) error {
	if expr == nil {
		return nil
	}
	for _, condition := range expr.Conditions {
		if condition == nil {
			return errors.BadRequest("BAD_REQUEST", "过滤条件不能为空")
		}
		if err := rewrite(condition); err != nil {
			return err
		}
	}
	for _, group := range expr.Groups {
		if err := rewriteListConditions(group, rewrite); err != nil {
			return err
		}
	}
	return nil
}

func idSetCondition(condition *paginationV1.FilterCondition, field string, ids []uint32) {
	*condition = paginationV1.FilterCondition{Field: field, Op: paginationV1.Operator_IN}
	for _, id := range ids {
		condition.Values = append(condition.Values, strconv.FormatUint(uint64(id), 10))
	}
	if len(ids) == 0 {
		condition.ValueOneof = &paginationV1.FilterCondition_Value{Value: "[]"}
	}
}

func (r *userRepo) rewriteUserRelationCondition(ctx context.Context, condition *paginationV1.FilterCondition) error {
	field := condition.GetField()
	switch field {
	case "role_id", "role_ids", "org_unit_id", "org_unit_ids", "position_id", "position_ids":
	default:
		return nil
	}
	if condition.GetOp() != paginationV1.Operator_EQ && condition.GetOp() != paginationV1.Operator_IN {
		return errors.BadRequest("BAD_REQUEST", "用户关联字段只支持等值或集合筛选")
	}
	checked, err := listquery.Prepare(&paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_FilterExpr{FilterExpr: &paginationV1.FilterExpr{Type: paginationV1.ExprType_AND, Conditions: []*paginationV1.FilterCondition{condition}}}}, listquery.Policy{FilterFields: []string{field}, UnsignedFields: map[string]int{field: 32}}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return err
	}
	normalized := checked.GetFilterExpr().GetConditions()[0]
	values := normalized.GetValues()
	if normalized.GetOp() == paginationV1.Operator_EQ {
		values = []string{normalized.GetValue()}
	}
	ids := make([]uint32, 0, len(values))
	for _, value := range values {
		id, parseErr := strconv.ParseUint(value, 10, 32)
		if parseErr != nil {
			return errors.BadRequest("BAD_REQUEST", "用户关联 ID 无效")
		}
		ids = append(ids, uint32(id))
	}
	var userIDs []uint32
	switch field {
	case "role_id", "role_ids":
		userIDs, err = r.queryUserIDsByRelationIDs(ctx, ids, nil, nil)
	case "org_unit_id", "org_unit_ids":
		userIDs, err = r.queryUserIDsByRelationIDs(ctx, nil, ids, nil)
	case "position_id", "position_ids":
		userIDs, err = r.queryUserIDsByRelationIDs(ctx, nil, nil, ids)
	}
	if err != nil {
		return err
	}
	idSetCondition(condition, "id", userIDs)
	return nil
}

func (r *InternalMessageRecipientRepo) rewriteMessageCondition(ctx context.Context, condition *paginationV1.FilterCondition) error {
	if condition.GetField() != "title" && condition.GetField() != "content" {
		return nil
	}
	checked, err := listquery.Prepare(&paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_FilterExpr{FilterExpr: &paginationV1.FilterExpr{Type: paginationV1.ExprType_AND, Conditions: []*paginationV1.FilterCondition{condition}}}}, listquery.Policy{FilterFields: []string{"title", "content"}}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return err
	}
	selectors, err := entFilter.NewStructuredFilter().BuildSelectors(checked.GetFilterExpr())
	if err != nil {
		return err
	}
	// 与标题回填一致读取父消息；收件人归属仍由外层查询约束。 / Match parent-message hydration; the outer recipient query still enforces ownership.
	ids, err := r.entClient.Client().InternalMessage.Query().Modify(selectors...).IDs(appViewer.NewSystemViewerContext(ctx))
	if err != nil {
		return err
	}
	idSetCondition(condition, "message_id", ids)
	return nil
}
