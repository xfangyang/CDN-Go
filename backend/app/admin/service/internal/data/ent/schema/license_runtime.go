package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type LicenseRuntime struct{ ent.Schema }

func (LicenseRuntime) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_license_runtime", Checks: map[string]string{"cdn_license_runtime_singleton": "id = 1", "cdn_license_runtime_revision_positive": "revision > 0"}}}
}
func (LicenseRuntime) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (LicenseRuntime) Fields() []ent.Field {
	return []ent.Field{
		field.String("deployment_id").Unique(), field.String("credential_ciphertext").Sensitive(), field.Bytes("signed_grant").Optional().Sensitive(), field.Uint64("revision").Default(1), field.Uint64("binding_generation").Default(0), field.Uint64("license_id").Default(0),
		field.Time("last_trusted_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}), field.Time("last_checked_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}), field.String("blocked_reason").Default(""), field.String("last_error").Default(""),
	}
}
