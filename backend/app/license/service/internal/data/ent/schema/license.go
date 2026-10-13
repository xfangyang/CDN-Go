package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// License 遵循 M1-01 独立授权库约定。 / License belongs only to the license database.
type License struct{ ent.Schema }

func (License) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_licenses", Checks: map[string]string{
		"lic_licenses_status_enum":            "status IN ('ACTIVE', 'SUSPENDED', 'REVOKED')",
		"lic_licenses_snapshot_bounds":        "duration_days > 0 AND node_limit > 0 AND grace_days >= 0 AND offline_lease_hours > 0",
		"lic_licenses_id_positive":            "id > 0",
		"lic_licenses_activation_times":       "(first_activated_at IS NULL AND valid_from IS NULL AND expires_at IS NULL) OR (first_activated_at IS NOT NULL AND valid_from IS NOT NULL AND expires_at IS NOT NULL AND expires_at > valid_from)",
		"lic_licenses_generation_nonnegative": "binding_generation >= 0",
		"lic_licenses_customer_id_positive":   "customer_id > 0",
		"lic_licenses_template_id_positive":   "template_id > 0",
		"lic_licenses_revision_positive":      "revision > 0",
	}}}
}
func (License) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (License) Fields() []ent.Field {
	return []ent.Field{
		field.Enum("status").Values("ACTIVE", "SUSPENDED", "REVOKED").Default("ACTIVE"),
		field.Int32("duration_days").Positive(),
		field.Int32("node_limit").Positive(),
		field.Int32("grace_days").NonNegative().Default(7),
		field.Int32("offline_lease_hours").Positive().Default(72),
		field.JSON("features", []string{}).Default([]string{}),
		field.Time("first_activated_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.Time("valid_from").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.Time("expires_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.Uint64("binding_generation").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Default(0),
		field.Uint64("customer_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("template_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("revision").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Default(1),
	}
}
func (License) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("customer_id", "status"),
	}
}
func (License) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("customer", Customer.Type).Ref("license_customers").Field("customer_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("template", Template.Type).Ref("license_templates").Field("template_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("activation_code_licenses", ActivationCode.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("binding_licenses", Binding.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("check_event_licenses", CheckEvent.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("change_log_licenses", ChangeLog.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("order_licenses", Order.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
