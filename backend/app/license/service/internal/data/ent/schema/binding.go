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

// Binding 遵循 M1-01 独立授权库约定。 / Binding belongs only to the license database.
type Binding struct{ ent.Schema }

func (Binding) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_bindings", Checks: map[string]string{
		"lic_bindings_credential_ciphertext_format": "credential_ciphertext IS NULL OR credential_ciphertext ~ '^enc:v1:[A-Za-z0-9_-]{1,64}:[A-Za-z0-9_-]+$'",
		"lic_bindings_generation_positive":          "generation > 0",
		"lic_bindings_id_positive":                  "id > 0",
		"lic_bindings_credential_hash_format":       "credential_hash ~ '^[0-9a-f]{64}$'",
		"lic_bindings_machine_hash_format":          "machine_code_hash IS NULL OR machine_code_hash ~ '^[0-9a-f]{64}$'",
		"lic_bindings_active_credential":            "released_at IS NOT NULL OR credential_ciphertext IS NOT NULL",
		"lic_bindings_license_id_positive":          "license_id > 0",
	}}}
}
func (Binding) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Binding) Fields() []ent.Field {
	return []ent.Field{
		field.String("deployment_id").NotEmpty().SchemaType(map[string]string{dialect.Postgres: "uuid"}),
		field.Uint64("generation").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.String("bound_ip").NotEmpty().SchemaType(map[string]string{dialect.Postgres: "inet"}),
		field.String("pending_ip").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "inet"}),
		field.String("machine_code_hash").Optional().Nillable().Sensitive(),
		field.String("credential_hash").NotEmpty().MaxLen(64).Sensitive(),
		field.String("credential_ciphertext").Optional().Nillable().Sensitive(),
		field.Time("released_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.Time("last_checked_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.Uint64("license_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
	}
}
func (Binding) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("license_id").Unique().Annotations(entsql.IndexWhere("released_at IS NULL")),
		index.Fields("deployment_id").Unique().Annotations(entsql.IndexWhere("released_at IS NULL")),
		index.Fields("license_id", "generation").Unique(),
	}
}
func (Binding) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("license", License.Type).Ref("binding_licenses").Field("license_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("activation_code_bindings", ActivationCode.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("check_event_bindings", CheckEvent.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
