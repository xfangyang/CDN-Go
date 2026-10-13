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

// Account 遵循 M1-01 独立授权库约定。 / Account belongs only to the license database.
type Account struct{ ent.Schema }

func (Account) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_accounts", Checks: map[string]string{
		"lic_accounts_kind_enum":              "kind IN ('SELLER', 'STORE')",
		"lic_accounts_totp_ciphertext_format": "totp_ciphertext IS NULL OR totp_ciphertext ~ '^enc:v1:[A-Za-z0-9_-]{1,64}:[A-Za-z0-9_-]+$'",
		"lic_accounts_id_positive":            "id > 0",
		"lic_accounts_revision_positive":      "revision > 0",
	}}}
}
func (Account) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Account) Fields() []ent.Field {
	return []ent.Field{
		field.Enum("kind").Values("SELLER", "STORE"),
		field.String("username").NotEmpty(),
		field.String("password_hash").NotEmpty().Sensitive(),
		field.String("totp_ciphertext").Optional().Nillable().Sensitive(),
		field.Bool("enabled").Default(true),
		field.Bool("must_change_password").Default(true),
		field.Uint64("revision").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Default(1),
	}
}
func (Account) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("kind", "username").Unique(),
	}
}
func (Account) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("store_account_accounts", StoreAccount.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("account_role_accounts", AccountRole.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("order_reviewers", Order.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
