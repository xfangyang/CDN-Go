package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type TrafficPack struct{ ent.Schema }

func (TrafficPack) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_traffic_pack",
		Checks: map[string]string{
			"cdn_traffic_pack_price":      "price >= 0 AND price <> 'NaN'",
			"cdn_traffic_pack_amount":     "traffic_bytes > 0",
			"cdn_traffic_pack_valid_days": "valid_days > 0 AND valid_days <= 4294967295",
			"cdn_traffic_pack_revision":   "revision > 0",
		},
	}}
}

func (TrafficPack) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (TrafficPack) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty().MaxLen(128),
		field.Int64("traffic_bytes").Positive(),
		field.Uint32("valid_days").Positive(),
		entitlementPriceField(),
		field.JSON("plan_ids", []uint64{}).Default([]uint64{}),
		field.Bool("enabled").Default(false),
		field.Uint64("revision").Positive().Default(1),
	}
}
