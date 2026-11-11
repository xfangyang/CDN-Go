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

type UserTrafficPack struct{ ent.Schema }

func (UserTrafficPack) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_user_traffic_pack",
		Checks: map[string]string{
			"cdn_user_traffic_pack_identity": "user_id > 0 AND user_id <= 4294967295 AND order_id > 0",
			"cdn_user_traffic_pack_balance":  "traffic_bytes > 0 AND remaining_bytes >= 0 AND remaining_bytes <= traffic_bytes",
			"cdn_user_traffic_pack_term":     "expires_at > purchased_at",
		},
	}}
}

func (UserTrafficPack) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (UserTrafficPack) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.Uint64("user_package_id").Positive().Immutable(),
		field.Uint64("traffic_pack_id").Positive().Immutable(),
		field.Uint64("order_id").Positive().Immutable().Unique(),
		field.String("name").NotEmpty().MaxLen(128).Immutable(),
		field.Time("purchased_at").Immutable(),
		field.Int64("traffic_bytes").Positive().Immutable(),
		field.Int64("remaining_bytes").NonNegative(),
		field.Time("expires_at").Immutable(),
	}
}

func (UserTrafficPack) Edges() []ent.Edge {
	restrict := entsql.OnDelete(entsql.Restrict)
	return []ent.Edge{
		edge.To("user_package", UserPackage.Type).Field("user_package_id").Required().Unique().Immutable().Annotations(restrict),
		edge.To("traffic_pack", TrafficPack.Type).Field("traffic_pack_id").Required().Unique().Immutable().Annotations(restrict),
	}
}

func (UserTrafficPack) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "id"),
		index.Fields("user_package_id", "expires_at", "id"),
		index.Fields("traffic_pack_id"),
	}
}
