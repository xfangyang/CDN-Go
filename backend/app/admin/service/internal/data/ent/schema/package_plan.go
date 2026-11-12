package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"cdn-go/pkg/money"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type PackagePlan struct{ ent.Schema }

func (PackagePlan) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_package_plan",
		Checks: map[string]string{
			"cdn_package_plan_revision_positive":  "revision > 0",
			"cdn_package_plan_quotas_nonnegative": "traffic_quota_bytes >= 0 AND bandwidth_limit_bps >= 0 AND connection_limit >= 0 AND domain_limit >= 0 AND root_domain_limit >= 0 AND nonstd_port_limit >= 0 AND stream_port_limit >= 0 AND cert_limit >= 0",
			"cdn_package_plan_prices_nonnegative": "price_month >= 0 AND price_quarter >= 0 AND price_year >= 0",
			"cdn_package_plan_sale_scope":         "sale_scope IN ('PUBLIC', 'ASSIGNED')",
			"cdn_package_plan_website_limit":      "website_limit BETWEEN 0 AND 4294967295",
		},
	}}
}

func (PackagePlan) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (PackagePlan) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty().MaxLen(128),
		field.Text("description").Default(""),
		field.Uint64("group_id").Positive(),
		field.Uint64("area_id").Positive(),
		field.Enum("sale_scope").Values("PUBLIC", "ASSIGNED"),
		field.Bool("enabled").Default(false),
		field.Uint32("sort").Default(0),
		field.Uint64("line_group_id").Positive(),
		field.Uint64("backup_line_group_id").Positive().Optional().Nillable(),
		field.Uint64("root_domain_id").Positive(),
		field.Int64("traffic_quota_bytes").NonNegative().Default(0),
		field.Int64("bandwidth_limit_bps").NonNegative().Default(0),
		field.Uint32("connection_limit").Default(0),
		field.Uint32("domain_limit").Default(0),
		field.Uint32("website_limit").Default(0),
		field.Uint32("root_domain_limit").Default(0),
		field.Uint32("nonstd_port_limit").Default(0),
		field.Uint32("stream_port_limit").Default(0),
		field.Uint32("cert_limit").Default(0),
		field.Bool("custom_cc_allowed").Default(false),
		field.Bool("websocket").Default(false),
		field.Bool("http3").Default(false),
		field.Bool("waf").Default(false),
		field.Bool("l2").Default(false),
		packagePlanPriceField("price_month"),
		packagePlanPriceField("price_quarter"),
		packagePlanPriceField("price_year"),
		field.Uint64("revision").Default(1),
	}
}

// Test SQLite uses text to preserve the same exact Scanner/Valuer as PostgreSQL.
func packagePlanPriceField(name string) ent.Field {
	return field.Other(name, money.Amount{}).Optional().Nillable().SchemaType(map[string]string{
		dialect.Postgres: money.SQLType,
		dialect.SQLite:   "text",
	})
}

func (PackagePlan) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", PackageGroup.Type).Field("group_id").Required().Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("area", Area.Type).Field("area_id").Required().Unique(),
		edge.To("line_group", LineGroup.Type).Field("line_group_id").Required().Unique(),
		edge.To("backup_line_group", LineGroup.Type).Field("backup_line_group_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("root_domain", RootDomain.Type).Field("root_domain_id").Required().Unique(),
		edge.To("assignments", PackagePlanAssignment.Type),
	}
}

func (PackagePlan) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "enabled", "sort"),
		index.Fields("area_id"),
		index.Fields("line_group_id", "root_domain_id"),
		index.Fields("backup_line_group_id", "root_domain_id"),
		index.Fields("root_domain_id"),
	}
}
