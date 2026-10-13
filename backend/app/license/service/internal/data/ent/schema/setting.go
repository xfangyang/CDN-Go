package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Setting 遵循 M1-01 独立授权库约定。 / Setting belongs only to the license database.
type Setting struct{ ent.Schema }

func (Setting) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_settings", Checks: map[string]string{
		"lic_settings_secret_ciphertext_format": "secret_ciphertext IS NULL OR secret_ciphertext ~ '^enc:v1:[A-Za-z0-9_-]{1,64}:[A-Za-z0-9_-]+$'",
		"lic_settings_id_positive":              "id > 0",
		"lic_settings_revision_positive":        "revision > 0",
	}}}
}
func (Setting) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Setting) Fields() []ent.Field {
	return []ent.Field{
		field.String("key").NotEmpty(),
		field.JSON("public_value", map[string]any{}).Default(map[string]any{}),
		field.String("secret_ciphertext").Optional().Nillable().Sensitive(),
		field.Uint64("revision").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Default(1),
	}
}
func (Setting) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("key").Unique(),
	}
}
