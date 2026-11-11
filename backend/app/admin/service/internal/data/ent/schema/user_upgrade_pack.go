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

type UserUpgradePack struct{ ent.Schema }

func (UserUpgradePack) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_user_upgrade_pack",
		Checks: map[string]string{
			"cdn_user_upgrade_pack_identity": "user_id > 0 AND user_id <= 4294967295 AND order_id > 0",
			"cdn_user_upgrade_pack_type":     "type IN ('TRAFFIC', 'DOMAIN', 'ROOT_DOMAIN', 'NONSTD_PORT', 'STREAM_PORT', 'CUSTOM_CC')",
			"cdn_user_upgrade_pack_quantity": "quantity > 0 AND (type = 'TRAFFIC' OR quantity <= 4294967295)",
		},
	}}
}

func (UserUpgradePack) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (UserUpgradePack) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.Uint64("user_package_id").Positive().Immutable(),
		field.Uint64("upgrade_pack_id").Positive().Immutable(),
		field.Uint64("order_id").Positive().Immutable().Unique(),
		field.String("name").NotEmpty().MaxLen(128).Immutable(),
		field.Time("purchased_at").Immutable(),
		field.Enum("type").Values("TRAFFIC", "DOMAIN", "ROOT_DOMAIN", "NONSTD_PORT", "STREAM_PORT", "CUSTOM_CC").Immutable(),
		field.Int64("quantity").Positive().Immutable(),
	}
}

func (UserUpgradePack) Edges() []ent.Edge {
	restrict := entsql.OnDelete(entsql.Restrict)
	return []ent.Edge{
		edge.To("user_package", UserPackage.Type).Field("user_package_id").Required().Unique().Immutable().Annotations(restrict),
		edge.To("upgrade_pack", UpgradePack.Type).Field("upgrade_pack_id").Required().Unique().Immutable().Annotations(restrict),
	}
}

func (UserUpgradePack) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "id"),
		index.Fields("user_package_id", "purchased_at", "id"),
		index.Fields("upgrade_pack_id"),
	}
}
