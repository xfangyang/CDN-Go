package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"cdn-go/pkg/money"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type MarketingRule struct{ ent.Schema }

func (MarketingRule) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_marketing_rule",
		Checks: map[string]string{
			"cdn_marketing_rule_category": "category IN ('NEW', 'RENEW', 'UPGRADE_PACK', 'TRAFFIC_PACK')",
			"cdn_marketing_rule_discount": "discount_type IN ('PERCENT', 'AMOUNT') AND discount_value >= 0 AND discount_value <> 'NaN' AND (discount_type <> 'PERCENT' OR CAST(discount_value AS NUMERIC) BETWEEN 1 AND 100)",
			"cdn_marketing_rule_duration": "duration IS NULL OR (category IN ('NEW', 'RENEW') AND duration IN ('MONTH', 'QUARTER', 'YEAR'))",
			"cdn_marketing_rule_window":   "starts_at < ends_at",
			"cdn_marketing_rule_revision": "revision > 0",
		},
	}}
}

func (MarketingRule) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (MarketingRule) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty().MaxLen(128),
		field.JSON("user_group_ids", []uint64{}).Default([]uint64{}),
		field.Enum("category").Values("NEW", "RENEW", "UPGRADE_PACK", "TRAFFIC_PACK"),
		field.Enum("discount_type").Values("PERCENT", "AMOUNT"),
		marketingAmountField("discount_value"),
		field.Enum("duration").Values("MONTH", "QUARTER", "YEAR").Optional().Nillable(),
		field.Time("starts_at"),
		field.Time("ends_at"),
		field.Int32("priority").Default(0),
		field.Bool("enabled").Default(true),
		field.Uint64("revision").Positive().Default(1),
	}
}

func (MarketingRule) Indexes() []ent.Index {
	return []ent.Index{index.Fields("category", "enabled", "priority", "id")}
}

// Keep exact decimal strings in SQLite fixtures and NUMERIC(20,6) in PostgreSQL.
func marketingAmountField(name string) ent.Field {
	return field.Other(name, money.Amount{}).SchemaType(map[string]string{
		dialect.Postgres: money.SQLType,
		dialect.SQLite:   "text",
	})
}
