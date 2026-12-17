package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// AccountSecurity stores server-owned first-login and credential revision state. / 保存首次改密与安全代次。
type AccountSecurity struct{ ent.Schema }

func (AccountSecurity) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_account_security", Checks: map[string]string{"cdn_account_security_version_check": "version > 0"}}}
}
func (AccountSecurity) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}, business.UserID{}}
}
func (AccountSecurity) Fields() []ent.Field {
	return []ent.Field{field.Bool("must_change_password").Default(false), field.Uint64("version").Default(1), field.Bool("seed_role_migrated").Default(false)}
}
func (AccountSecurity) Indexes() []ent.Index { return []ent.Index{index.Fields("user_id").Unique()} }
