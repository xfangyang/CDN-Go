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

// CheckEvent 遵循 M1-01 独立授权库约定。 / CheckEvent belongs only to the license database.
type CheckEvent struct{ ent.Schema }

func (CheckEvent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_check_events", Checks: map[string]string{
		"lic_check_events_id_positive":         "id > 0",
		"lic_check_events_license_id_positive": "license_id > 0",
		"lic_check_events_binding_id_positive": "binding_id > 0",
	}}}
}
func (CheckEvent) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (CheckEvent) Fields() []ent.Field {
	return []ent.Field{
		field.String("result").NotEmpty(),
		field.String("source_ip").NotEmpty().SchemaType(map[string]string{dialect.Postgres: "inet"}),
		field.String("master_version").Default(""),
		field.Uint64("node_count").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Default(0),
		field.Uint64("site_count").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Default(0),
		field.Uint64("license_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Optional().Nillable(),
		field.Uint64("binding_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Optional().Nillable(),
	}
}
func (CheckEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("created_at"),
		index.Fields("license_id", "created_at"),
	}
}
func (CheckEvent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("license", License.Type).Ref("check_event_licenses").Field("license_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("binding", Binding.Type).Ref("check_event_bindings").Field("binding_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
