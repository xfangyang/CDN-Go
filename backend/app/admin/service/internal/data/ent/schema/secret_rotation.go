package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// SecretRotation contains progress metadata only. / M2-08 不保存密钥、明文或密文副本。
type SecretRotation struct{ ent.Schema }

func (SecretRotation) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_secret_rotation", Checks: map[string]string{"cdn_secret_rotation_singleton": "id = 1", "cdn_secret_rotation_revision_positive": "revision > 0"}}}
}
func (SecretRotation) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (SecretRotation) Fields() []ent.Field {
	return []ent.Field{
		field.String("target_key_id").NotEmpty(), field.Uint32("scope").Default(0), field.Uint64("cursor").Default(0),
		field.String("cursor_key").Default(""), field.Uint64("scanned").Default(0), field.Uint64("rewritten").Default(0), field.Bool("verifying").Default(false),
		field.Enum("status").Values("RUNNING", "COMPLETE").Default("RUNNING"), field.Uint64("revision").Default(1),
	}
}
