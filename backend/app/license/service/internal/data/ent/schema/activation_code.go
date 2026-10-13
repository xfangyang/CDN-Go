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

// ActivationCode 遵循 M1-01 独立授权库约定。 / ActivationCode belongs only to the license database.
type ActivationCode struct{ ent.Schema }

func (ActivationCode) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_activation_codes", Checks: map[string]string{
		"lic_activation_codes_purpose_enum":        "purpose IN ('INITIAL', 'REBIND')",
		"lic_activation_codes_generation_positive": "generation > 0",
		"lic_activation_codes_id_positive":         "id > 0",
		"lic_activation_codes_hash_format":         "code_hash ~ '^[0-9a-f]{64}$'",
		"lic_activation_codes_consumed_binding":    "(consumed_at IS NULL AND binding_id IS NULL) OR (consumed_at IS NOT NULL AND binding_id IS NOT NULL AND activation_request_hash IS NOT NULL AND activation_result IS NOT NULL)",
		"lic_activation_codes_license_id_positive": "license_id > 0",
		"lic_activation_codes_order_id_positive":   "order_id > 0",
		"lic_activation_codes_binding_id_positive": "binding_id > 0",
	}}}
}
func (ActivationCode) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (ActivationCode) Fields() []ent.Field {
	return []ent.Field{
		field.String("code_hash").NotEmpty().MaxLen(64).Sensitive(),
		field.Enum("purpose").Values("INITIAL", "REBIND"),
		field.Uint64("generation").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Time("expires_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("consumed_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.Time("revoked_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.Bytes("activation_result").Optional().Sensitive(),
		field.String("activation_request_hash").Optional().Nillable().Sensitive(),
		field.Uint64("license_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("order_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Optional().Nillable(),
		field.Uint64("binding_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Optional().Nillable(),
	}
}
func (ActivationCode) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("code_hash").Unique(),
		index.Fields("license_id").Unique().Annotations(entsql.IndexWhere("consumed_at IS NULL AND revoked_at IS NULL")),
		index.Fields("expires_at"),
	}
}
func (ActivationCode) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("license", License.Type).Ref("activation_code_licenses").Field("license_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("order", Order.Type).Ref("activation_code_orders").Field("order_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("binding", Binding.Type).Ref("activation_code_bindings").Field("binding_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("download_token_activation_codes", DownloadToken.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
