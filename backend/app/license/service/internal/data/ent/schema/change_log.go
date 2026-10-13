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

// ChangeLog 遵循 M1-01 独立授权库约定。 / ChangeLog belongs only to the license database.
type ChangeLog struct{ ent.Schema }

func (ChangeLog) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_change_logs", Checks: map[string]string{
		"lic_change_logs_actor_kind_enum":      "actor_kind IN ('SELLER', 'STORE', 'SYSTEM')",
		"lic_change_logs_id_positive":          "id > 0",
		"lic_change_logs_license_id_positive":  "license_id > 0",
		"lic_change_logs_customer_id_positive": "customer_id > 0",
	}}}
}
func (ChangeLog) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (ChangeLog) Fields() []ent.Field {
	return []ent.Field{
		field.String("action").NotEmpty(),
		field.Enum("actor_kind").Values("SELLER", "STORE", "SYSTEM"),
		field.Uint64("actor_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Default(0),
		field.String("reason").Default(""),
		field.JSON("details", map[string]string{}).Default(map[string]string{}),
		field.Uint64("license_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Optional().Nillable(),
		field.Uint64("customer_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Optional().Nillable(),
	}
}
func (ChangeLog) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("license_id", "action", "created_at"),
		index.Fields("customer_id", "created_at"),
	}
}
func (ChangeLog) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("license", License.Type).Ref("change_log_licenses").Field("license_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("customer", Customer.Type).Ref("change_log_customers").Field("customer_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
