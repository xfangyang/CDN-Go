package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"cdn-go/pkg/money"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type UpgradePack struct{ ent.Schema }

func (UpgradePack) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_upgrade_pack",
		Checks: map[string]string{
			"cdn_upgrade_pack_price":    "price >= 0 AND price <> 'NaN'",
			"cdn_upgrade_pack_type":     "type IN ('TRAFFIC', 'DOMAIN', 'ROOT_DOMAIN', 'NONSTD_PORT', 'STREAM_PORT', 'CUSTOM_CC')",
			"cdn_upgrade_pack_quantity": "quantity > 0 AND (type = 'TRAFFIC' OR quantity <= 4294967295)",
			"cdn_upgrade_pack_revision": "revision > 0",
		},
	}}
}

func (UpgradePack) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (UpgradePack) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty().MaxLen(128),
		field.Enum("type").Values("TRAFFIC", "DOMAIN", "ROOT_DOMAIN", "NONSTD_PORT", "STREAM_PORT", "CUSTOM_CC"),
		field.Int64("quantity").Positive(),
		entitlementPriceField(),
		field.JSON("plan_ids", []uint64{}).Default([]uint64{}),
		field.Bool("enabled").Default(false),
		field.Uint64("revision").Positive().Default(1),
	}
}

// Ent uses a text column in SQLite tests so money.Amount scans losslessly.
func entitlementPriceField() ent.Field {
	return field.Other("price", money.Amount{}).SchemaType(map[string]string{
		dialect.Postgres: money.SQLType,
		dialect.SQLite:   "text",
	})
}
