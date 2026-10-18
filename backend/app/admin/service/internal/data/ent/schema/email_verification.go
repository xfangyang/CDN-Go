package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// EmailVerification is authoritative so consumption and account writes commit together. / 验证码与业务同事务。
type EmailVerification struct{ ent.Schema }

func (EmailVerification) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_email_verifications", Checks: map[string]string{"cdn_email_verification_attempts": "attempts >= 0 AND attempts <= 5"}}}
}
func (EmailVerification) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (EmailVerification) Fields() []ent.Field {
	return []ent.Field{
		field.String("portal"), field.String("email"), field.Enum("purpose").Values("REGISTER", "RESET_PASSWORD", "BIND_EMAIL"), field.Uint64("owner_id").Default(0), field.Uint64("security_version").Default(0),
		field.String("code_hash").Sensitive(), field.JSON("previous_codes", []map[string]string{}).Optional().Sensitive(), field.Int32("attempts").Default(0), field.Time("sent_at"), field.Time("expires_at"), field.Time("consumed_at").Optional().Nillable(),
	}
}
func (EmailVerification) Indexes() []ent.Index {
	return []ent.Index{index.Fields("portal", "email", "purpose", "owner_id").Unique(), index.Fields("portal", "email", "sent_at"), index.Fields("owner_id"), index.Fields("expires_at")}
}
