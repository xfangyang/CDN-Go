package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// EmailVerification stores only a salted code hash; delivery lives in the same transaction's encrypted outbox.
// 邮箱验证码只存加盐哈希，发送消息与验证码在同一事务持久化。
type EmailVerification struct{ ent.Schema }

func (EmailVerification) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_email_verifications", Checks: map[string]string{
		"lic_email_verifications_id_positive": "id > 0",
		"lic_email_verifications_attempts": "attempts >= 0 AND attempts <= 5",
	}}}
}
func (EmailVerification) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (EmailVerification) Fields() []ent.Field {
	return []ent.Field{
		field.String("email").NotEmpty(),
		field.Enum("purpose").Values("REGISTER", "RESET_PASSWORD"),
		field.String("code_hash").NotEmpty().Sensitive(),
		field.Int32("attempts").Default(0),
		field.Time("expires_at"),
		field.Time("sent_at"),
		field.Time("consumed_at").Optional().Nillable(),
	}
}
func (EmailVerification) Indexes() []ent.Index {
	return []ent.Index{index.Fields("email", "purpose").Unique(), index.Fields("expires_at")}
}
