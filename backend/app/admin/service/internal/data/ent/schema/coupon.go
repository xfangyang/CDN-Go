package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type Coupon struct{ ent.Schema }

func (Coupon) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_coupon",
		Checks: map[string]string{
			"cdn_coupon_code":     "length(code) > 0 AND trim(code) = code",
			"cdn_coupon_discount": "discount_type IN ('PERCENT', 'AMOUNT') AND discount_value >= 0 AND discount_value <> 'NaN' AND (discount_type <> 'PERCENT' OR CAST(discount_value AS NUMERIC) BETWEEN 1 AND 100)",
			"cdn_coupon_limits":   "total_limit >= 0 AND per_user_limit >= 0 AND min_amount >= 0 AND min_amount <> 'NaN'",
			"cdn_coupon_window":   "starts_at < ends_at",
			"cdn_coupon_revision": "revision > 0",
		},
	}}
}

func (Coupon) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (Coupon) Fields() []ent.Field {
	return []ent.Field{
		field.String("code").NotEmpty().MaxLen(128).Unique(),
		field.Enum("discount_type").Values("PERCENT", "AMOUNT"),
		marketingAmountField("discount_value"),
		marketingAmountField("min_amount"),
		field.Uint64("total_limit").Default(0),
		field.Uint64("per_user_limit").Default(0),
		field.JSON("categories", []string{}).Default([]string{}),
		field.JSON("plan_ids", []uint64{}).Default([]uint64{}),
		field.Time("starts_at"),
		field.Time("ends_at"),
		field.Bool("enabled").Default(true),
		field.Uint64("revision").Positive().Default(1),
	}
}
