package data

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/coupon"
	"cdn-go/app/admin/service/internal/data/ent/couponusage"
	"cdn-go/app/admin/service/internal/data/ent/marketingrule"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/usergroup"
	"cdn-go/pkg/money"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type MarketingRepo struct {
	nodes *NodeRepo
}

func NewMarketingRepo(nodes *NodeRepo) *MarketingRepo {
	return &MarketingRepo{nodes: nodes}
}

func marketingNotFound() error {
	return pb.ErrorPackageMarketingErrorReasonNotFound("折扣规则或优惠码不存在")
}

func marketingRevisionConflict() error {
	return pb.ErrorPackageMarketingErrorReasonConflictRevision("记录已更新，请刷新后重试")
}

func marketingCategoryCode(value pb.MarketingCategory) string {
	return strings.TrimPrefix(value.String(), "MARKETING_CATEGORY_")
}

func marketingCategoryFromCode(value string) pb.MarketingCategory {
	return pb.MarketingCategory(pb.MarketingCategory_value["MARKETING_CATEGORY_"+value])
}

func marketingDiscountCode(value pb.MarketingDiscountType) string {
	return strings.TrimPrefix(value.String(), "MARKETING_DISCOUNT_TYPE_")
}

func marketingDiscountFromCode(value string) pb.MarketingDiscountType {
	return pb.MarketingDiscountType(pb.MarketingDiscountType_value["MARKETING_DISCOUNT_TYPE_"+value])
}

func marketingPeriodCode(value pb.PackageBillingPeriod) string {
	return strings.TrimPrefix(value.String(), "PACKAGE_BILLING_PERIOD_")
}

func marketingRulePeriod(row *ent.MarketingRule) pb.PackageBillingPeriod {
	if row.Duration == nil {
		return pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED
	}
	return pb.PackageBillingPeriod(pb.PackageBillingPeriod_value["PACKAGE_BILLING_PERIOD_"+string(*row.Duration)])
}

func couponCategories(row *ent.Coupon) []pb.MarketingCategory {
	categories := make([]pb.MarketingCategory, 0, len(row.Categories))
	for _, category := range row.Categories {
		categories = append(categories, marketingCategoryFromCode(category))
	}
	return categories
}

func marketingRuleDTO(row *ent.MarketingRule) *pb.MarketingRule {
	return &pb.MarketingRule{
		Id: row.ID, Name: row.Name, UserGroupIds: row.UserGroupIds, Category: marketingCategoryFromCode(string(row.Category)),
		DiscountType: marketingDiscountFromCode(string(row.DiscountType)), DiscountValue: row.DiscountValue.String(),
		Duration: marketingRulePeriod(row), StartsAt: timestamppb.New(row.StartsAt), EndsAt: timestamppb.New(row.EndsAt),
		Priority: row.Priority, Enabled: &row.Enabled, Revision: row.Revision, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func couponDTO(row *ent.Coupon) *pb.Coupon {
	return &pb.Coupon{
		Id: row.ID, Code: row.Code, Categories: couponCategories(row), PlanIds: row.PlanIds,
		DiscountType: marketingDiscountFromCode(string(row.DiscountType)), DiscountValue: row.DiscountValue.String(),
		MinAmount: row.MinAmount.String(), TotalLimit: row.TotalLimit, PerUserLimit: row.PerUserLimit,
		StartsAt: timestamppb.New(row.StartsAt), EndsAt: timestamppb.New(row.EndsAt), Enabled: &row.Enabled,
		Revision: row.Revision, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func marketingWindow(start, end *timestamppb.Timestamp) (time.Time, time.Time, error) {
	for _, t := range []*timestamppb.Timestamp{start, end} {
		if err := t.CheckValid(); err != nil {
			return time.Time{}, time.Time{}, pb.ErrorPackageMarketingErrorReasonInvalidRequest("请选择有效的开始和结束时间").WithCause(err)
		}
	}
	// PostgreSQL timestamps preserve microsecond precision.
	startAt := start.AsTime().Truncate(time.Microsecond)
	endAt := end.AsTime().Truncate(time.Microsecond)
	if !startAt.Before(endAt) {
		return time.Time{}, time.Time{}, pb.ErrorPackageMarketingErrorReasonInvalidRequest("结束时间必须晚于开始时间")
	}
	return startAt, endAt, nil
}

func parseMarketingAmount(value string) (money.Amount, error) {
	amount, err := money.Parse(value)
	if err != nil {
		return money.Amount{}, pb.ErrorPackageMarketingErrorReasonInvalidRequest("金额或比例须为可精确存储的十进制值").WithCause(err)
	}
	if amount.Decimal().IsNegative() {
		return money.Amount{}, pb.ErrorPackageMarketingErrorReasonInvalidRequest("金额或比例须为非负值")
	}
	return amount, nil
}

func marketingReferenceIDs(values []uint64) ([]uint64, error) {
	ids := append([]uint64{}, values...)
	slices.Sort(ids)
	for i, id := range ids {
		if !biz.ValidNodeID(id) || (i > 0 && id == ids[i-1]) {
			return nil, pb.ErrorPackageMarketingErrorReasonInvalidRequest("适用范围包含无效或重复的记录 ID")
		}
	}
	return ids, nil
}

func setMarketingRule(ctx context.Context, c *ent.Client, m *ent.MarketingRuleMutation, d *pb.MarketingRule) error {
	name, err := biz.PackageName(d.GetName())
	if err != nil {
		return pb.ErrorPackageMarketingErrorReasonInvalidRequest("请填写有效的折扣规则名称").WithCause(err)
	}
	if !biz.ValidMarketingCategory(d.GetCategory()) || !biz.ValidMarketingDuration(d.GetCategory(), d.GetDuration()) {
		return pb.ErrorPackageMarketingErrorReasonInvalidRequest("适用购买动作或计费周期无效")
	}
	amount, err := parseMarketingAmount(d.GetDiscountValue())
	if err != nil {
		return err
	}
	if err = biz.ValidatePackageDiscount(d.GetDiscountType(), amount); err != nil {
		return err
	}
	start, end, err := marketingWindow(d.GetStartsAt(), d.GetEndsAt())
	if err != nil {
		return err
	}
	groups, err := marketingReferenceIDs(d.GetUserGroupIds())
	if err != nil {
		return err
	}
	if len(groups) != 0 {
		count, err := c.UserGroup.Query().Where(usergroup.IDIn(groups...)).Count(ctx)
		if err != nil {
			return err
		}
		if count != len(groups) {
			return pb.ErrorPackageMarketingErrorReasonInvalidRequest("适用用户组不存在")
		}
	}
	m.SetName(name)
	m.SetUserGroupIds(groups)
	m.SetCategory(marketingrule.Category(marketingCategoryCode(d.GetCategory())))
	m.SetDiscountType(marketingrule.DiscountType(marketingDiscountCode(d.GetDiscountType())))
	m.SetDiscountValue(amount)
	if d.GetDuration() == pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED {
		m.ClearDuration()
	} else {
		m.SetDuration(marketingrule.Duration(marketingPeriodCode(d.GetDuration())))
	}
	m.SetStartsAt(start)
	m.SetEndsAt(end)
	m.SetPriority(d.GetPriority())
	return nil
}

func (r *MarketingRepo) GetMarketingRule(ctx context.Context, id uint64) (*pb.MarketingRule, error) {
	if !biz.ValidNodeID(id) {
		return nil, marketingNotFound()
	}
	row, err := r.nodes.client.MarketingRule.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, marketingNotFound()
	}
	if err != nil {
		return nil, err
	}
	return marketingRuleDTO(row), nil
}

func (r *MarketingRepo) CreateMarketingRule(ctx context.Context, req *pb.CreateMarketingRuleRequest) (result *pb.MarketingRule, err error) {
	d := req.GetData()
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil {
		return nil, pb.ErrorPackageMarketingErrorReasonInvalidRequest("折扣规则参数无效")
	}
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		create := tx.MarketingRule.Create().SetNillableEnabled(d.Enabled)
		if e := setMarketingRule(ctx, tx.Client(), create.Mutation(), d); e != nil {
			return e
		}
		row, e := create.Save(ctx)
		if e != nil {
			return e
		}
		result = marketingRuleDTO(row)
		return nil
	})
	return result, err
}

func (r *MarketingRepo) changeMarketingRule(ctx context.Context, id, revision uint64,
	change func(context.Context, *ent.Tx, *ent.MarketingRule) (*ent.MarketingRule, error),
) (result *pb.MarketingRule, err error) {
	if !biz.ValidNodeID(id) {
		return nil, marketingNotFound()
	}
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := tx.MarketingRule.Get(ctx, id)
		if ent.IsNotFound(e) {
			return marketingNotFound()
		}
		if e != nil {
			return e
		}
		if row.Revision != revision || revision >= math.MaxInt64 {
			return marketingRevisionConflict()
		}
		next, e := change(ctx, tx, row)
		if ent.IsNotFound(e) {
			return marketingRevisionConflict()
		}
		if e != nil {
			return e
		}
		result = marketingRuleDTO(next)
		return nil
	})
	return result, err
}

func (r *MarketingRepo) UpdateMarketingRule(ctx context.Context, req *pb.UpdateMarketingRuleRequest) (*pb.MarketingRule, error) {
	d := req.GetData()
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil || d.Enabled != nil {
		return nil, pb.ErrorPackageMarketingErrorReasonInvalidRequest("折扣规则参数无效")
	}
	fields, err := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "name", "user_group_ids",
		"category", "discount_type", "discount_value", "duration", "starts_at", "ends_at", "priority")
	if err != nil {
		return nil, pb.ErrorPackageMarketingErrorReasonInvalidRequest("请选择允许修改的折扣规则字段").WithCause(err)
	}
	return r.changeMarketingRule(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.MarketingRule) (*ent.MarketingRule, error) {
		draft := marketingRuleDTO(row)
		mergeNodeFields(draft, d, fields)
		update := tx.MarketingRule.UpdateOne(row).Where(marketingrule.RevisionEQ(row.Revision)).AddRevision(1)
		if err := setMarketingRule(ctx, tx.Client(), update.Mutation(), draft); err != nil {
			return nil, err
		}
		return update.Save(ctx)
	})
}

func (r *MarketingRepo) SetMarketingRuleEnabled(ctx context.Context, req *pb.ChangeMarketingRuleStatusRequest, enabled bool) (*pb.MarketingRule, error) {
	return r.changeMarketingRule(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.MarketingRule) (*ent.MarketingRule, error) {
		if row.Enabled == enabled {
			return row, nil
		}
		return tx.MarketingRule.UpdateOne(row).Where(marketingrule.RevisionEQ(row.Revision)).SetEnabled(enabled).AddRevision(1).Save(ctx)
	})
}

func setCoupon(ctx context.Context, c *ent.Client, m *ent.CouponMutation, d *pb.Coupon) error {
	amount, err := parseMarketingAmount(d.GetDiscountValue())
	if err != nil {
		return err
	}
	if err = biz.ValidatePackageDiscount(d.GetDiscountType(), amount); err != nil {
		return err
	}
	minimum, err := parseMarketingAmount(d.GetMinAmount())
	if err != nil {
		return err
	}
	if d.GetTotalLimit() > math.MaxInt64 || d.GetPerUserLimit() > math.MaxInt64 {
		return pb.ErrorPackageMarketingErrorReasonInvalidRequest("优惠码使用上限超出范围")
	}
	start, end, err := marketingWindow(d.GetStartsAt(), d.GetEndsAt())
	if err != nil {
		return err
	}
	categories := append([]pb.MarketingCategory{}, d.GetCategories()...)
	slices.Sort(categories)
	categoryCodes := make([]string, 0, len(categories))
	for i, category := range categories {
		if !biz.ValidMarketingCategory(category) || (i > 0 && category == categories[i-1]) {
			return pb.ErrorPackageMarketingErrorReasonInvalidRequest("适用购买动作无效或重复")
		}
		categoryCodes = append(categoryCodes, marketingCategoryCode(category))
	}
	plans, err := marketingReferenceIDs(d.GetPlanIds())
	if err != nil {
		return err
	}
	if len(plans) != 0 {
		count, err := c.PackagePlan.Query().Where(packageplan.IDIn(plans...)).Count(ctx)
		if err != nil {
			return err
		}
		if count != len(plans) {
			return pb.ErrorPackageMarketingErrorReasonInvalidRequest("适用套餐方案不存在")
		}
	}
	m.SetDiscountType(coupon.DiscountType(marketingDiscountCode(d.GetDiscountType())))
	m.SetDiscountValue(amount)
	m.SetMinAmount(minimum)
	m.SetTotalLimit(d.GetTotalLimit())
	m.SetPerUserLimit(d.GetPerUserLimit())
	m.SetCategories(categoryCodes)
	m.SetPlanIds(plans)
	m.SetStartsAt(start)
	m.SetEndsAt(end)
	return nil
}

func couponCodeConflict(err error) error {
	const codeConstraint = "cdn_coupon_code_key"
	var pgxError *pgconn.PgError
	var pqError *pq.Error
	switch {
	case errors.As(err, &pgxError) && pgxError.Code == "23505" && pgxError.ConstraintName == codeConstraint,
		errors.As(err, &pqError) && pqError.Code == "23505" && pqError.Constraint == codeConstraint,
		ent.IsConstraintError(err) && strings.Contains(err.Error(), "UNIQUE constraint failed: cdn_coupon.code"):
		return pb.ErrorPackageMarketingErrorReasonCouponCodeConflict("优惠码已存在").WithCause(err)
	default:
		return err
	}
}

func (r *MarketingRepo) GetCoupon(ctx context.Context, id uint64) (*pb.Coupon, error) {
	if !biz.ValidNodeID(id) {
		return nil, marketingNotFound()
	}
	row, err := r.nodes.client.Coupon.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, marketingNotFound()
	}
	if err != nil {
		return nil, err
	}
	return couponDTO(row), nil
}

func (r *MarketingRepo) CreateCoupon(ctx context.Context, req *pb.CreateCouponRequest) (result *pb.Coupon, err error) {
	d := req.GetData()
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil {
		return nil, pb.ErrorPackageMarketingErrorReasonInvalidRequest("优惠码参数无效")
	}
	code, err := biz.NormalizeCouponCode(d.GetCode())
	if err != nil {
		return nil, err
	}
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		create := tx.Coupon.Create().SetCode(code).SetNillableEnabled(d.Enabled)
		if e := setCoupon(ctx, tx.Client(), create.Mutation(), d); e != nil {
			return e
		}
		row, e := create.Save(ctx)
		if e != nil {
			return couponCodeConflict(e)
		}
		result = couponDTO(row)
		return nil
	})
	return result, err
}

func (r *MarketingRepo) changeCoupon(ctx context.Context, id, revision uint64,
	change func(context.Context, *ent.Tx, *ent.Coupon) (*ent.Coupon, error),
) (result *pb.Coupon, err error) {
	if !biz.ValidNodeID(id) {
		return nil, marketingNotFound()
	}
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		q := tx.Coupon.Query().Where(coupon.IDEQ(id))
		if r.nodes.driver == "postgres" {
			q.ForUpdate()
		}
		row, e := q.Only(ctx)
		if ent.IsNotFound(e) {
			return marketingNotFound()
		}
		if e != nil {
			return e
		}
		if row.Revision != revision || revision >= math.MaxInt64 {
			return marketingRevisionConflict()
		}
		next, e := change(ctx, tx, row)
		if ent.IsNotFound(e) {
			return marketingRevisionConflict()
		}
		if e != nil {
			return e
		}
		result = couponDTO(next)
		return nil
	})
	return result, err
}

func (r *MarketingRepo) UpdateCoupon(ctx context.Context, req *pb.UpdateCouponRequest) (*pb.Coupon, error) {
	d := req.GetData()
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil || d.Enabled != nil {
		return nil, pb.ErrorPackageMarketingErrorReasonInvalidRequest("优惠码参数无效")
	}
	fields, err := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "code", "discount_type", "discount_value",
		"min_amount", "total_limit", "per_user_limit", "categories", "plan_ids", "starts_at", "ends_at")
	if err != nil {
		return nil, pb.ErrorPackageMarketingErrorReasonInvalidRequest("请选择允许修改的优惠码字段").WithCause(err)
	}
	return r.changeCoupon(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.Coupon) (*ent.Coupon, error) {
		draft := couponDTO(row)
		mergeNodeFields(draft, d, fields)
		code, err := biz.NormalizeCouponCode(draft.GetCode())
		if err != nil {
			return nil, err
		}
		update := tx.Coupon.UpdateOne(row).Where(coupon.RevisionEQ(row.Revision)).AddRevision(1)
		if code != row.Code {
			used, err := tx.CouponUsage.Query().Where(couponusage.CouponIDEQ(row.ID)).Exist(ctx)
			if err != nil {
				return nil, err
			}
			if used {
				return nil, pb.ErrorPackageMarketingErrorReasonCouponCodeLocked("优惠码已有使用记录，不能更改码值")
			}
			update.SetCode(code)
		}
		if err = setCoupon(ctx, tx.Client(), update.Mutation(), draft); err != nil {
			return nil, err
		}
		next, err := update.Save(ctx)
		return next, couponCodeConflict(err)
	})
}

func (r *MarketingRepo) SetCouponEnabled(ctx context.Context, req *pb.ChangeCouponStatusRequest, enabled bool) (*pb.Coupon, error) {
	return r.changeCoupon(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.Coupon) (*ent.Coupon, error) {
		if row.Enabled == enabled {
			return row, nil
		}
		return tx.Coupon.UpdateOne(row).Where(coupon.RevisionEQ(row.Revision)).SetEnabled(enabled).AddRevision(1).Save(ctx)
	})
}
