package data

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/coupon"
	"cdn-go/app/admin/service/internal/data/ent/couponusage"
	"cdn-go/app/admin/service/internal/data/ent/marketingrule"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"

	"entgo.io/ent/dialect/sql"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var marketingListIDs = map[string]int{"id": 63, "coupon_id": 63, "user_id": 32, "order_id": 63}

func prepareMarketingList(req *paging.PagingRequest, fields, projection []string) (*paging.PagingRequest, error) {
	return listquery.Prepare(req, listquery.Policy{
		FilterFields: fields, SortFields: fields, ProjectFields: projection, UnsignedFields: marketingListIDs,
	}, listquery.Scope{Portal: "admin"})
}

func (r *MarketingRepo) ListMarketingRules(ctx context.Context, req *paging.PagingRequest) (*pb.ListMarketingRulesResponse, error) {
	q, err := prepareMarketingList(req, []string{"id", "name", "enabled", "priority", "starts_at", "ends_at", "created_at", "updated_at"}, marketingrule.Columns)
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.MarketingRule.Query()
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(marketingrule.ByID(sql.OrderDesc()))
	}
	repo := crud.NewRepository[ent.MarketingRuleQuery, ent.MarketingRuleSelect, ent.MarketingRuleCreate, ent.MarketingRuleCreateBulk,
		ent.MarketingRuleUpdate, ent.MarketingRuleUpdateOne, ent.MarketingRuleDelete, predicate.MarketingRule, pb.MarketingRule, ent.MarketingRule](nil)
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
	items := make([]*pb.MarketingRule, 0, len(rows))
	for _, row := range rows {
		item := marketingRuleDTO(row)
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListMarketingRulesResponse{Items: items, Total: uint64(total)}, nil
}

func (r *MarketingRepo) ListCoupons(ctx context.Context, req *paging.PagingRequest) (*pb.ListCouponsResponse, error) {
	q, err := prepareMarketingList(req, []string{"id", "code", "enabled", "starts_at", "ends_at", "created_at", "updated_at"}, coupon.Columns)
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.Coupon.Query()
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(coupon.ByID(sql.OrderDesc()))
	}
	repo := crud.NewRepository[ent.CouponQuery, ent.CouponSelect, ent.CouponCreate, ent.CouponCreateBulk,
		ent.CouponUpdate, ent.CouponUpdateOne, ent.CouponDelete, predicate.Coupon, pb.Coupon, ent.Coupon](nil)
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
	items := make([]*pb.Coupon, 0, len(rows))
	for _, row := range rows {
		item := couponDTO(row)
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListCouponsResponse{Items: items, Total: uint64(total)}, nil
}

func (r *MarketingRepo) ListCouponUsages(ctx context.Context, req *paging.PagingRequest) (*pb.ListCouponUsagesResponse, error) {
	q, err := prepareMarketingList(req, []string{"id", "coupon_id", "user_id", "order_id", "created_at"}, []string{"id", "coupon_id", "user_id", "order_id", "created_at", "code"})
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.CouponUsage.Query()
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(couponusage.ByID(sql.OrderDesc()))
	}
	repo := crud.NewRepository[ent.CouponUsageQuery, ent.CouponUsageSelect, ent.CouponUsageCreate, ent.CouponUsageCreateBulk,
		ent.CouponUsageUpdate, ent.CouponUsageUpdateOne, ent.CouponUsageDelete, predicate.CouponUsage, pb.CouponUsage, ent.CouponUsage](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	if err != nil {
		return nil, err
	}
	rows, err := query.WithCoupon().All(ctx)
	if err != nil {
		return nil, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.CouponUsage, 0, len(rows))
	for _, row := range rows {
		parent, err := row.Edges.CouponOrErr()
		if err != nil {
			return nil, err
		}
		item := &pb.CouponUsage{Id: row.ID, CouponId: row.CouponID, UserId: row.UserID, OrderId: row.OrderID,
			Code: parent.Code, CreatedAt: timestamppb.New(row.CreatedAt)}
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListCouponUsagesResponse{Items: items, Total: uint64(total)}, nil
}
