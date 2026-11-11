package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type CouponUsage struct{ ent.Schema }

func (CouponUsage) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_coupon_usage",
		Checks: map[string]string{
			"cdn_coupon_usage_identity": "user_id > 0 AND user_id <= 4294967295 AND order_id > 0",
		},
	}}
}

func (CouponUsage) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (CouponUsage) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("coupon_id").Positive().Immutable(),
		field.Uint64("user_id").Positive().Immutable(),
		field.Uint64("order_id").Positive().Immutable().Unique(),
	}
}

func (CouponUsage) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("coupon", Coupon.Type).Field("coupon_id").Required().Unique().Immutable().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}

func (CouponUsage) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("coupon_id", "user_id", "id"),
		index.Fields("user_id", "id"),
	}
}
