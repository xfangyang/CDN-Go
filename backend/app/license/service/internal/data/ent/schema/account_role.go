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

// AccountRole 遵循 M1-01 独立授权库约定。 / AccountRole belongs only to the license database.
type AccountRole struct{ ent.Schema }

func (AccountRole) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_account_roles", Checks: map[string]string{
		"lic_account_roles_id_positive":         "id > 0",
		"lic_account_roles_account_id_positive": "account_id > 0",
		"lic_account_roles_role_id_positive":    "role_id > 0",
	}}}
}
func (AccountRole) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (AccountRole) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("account_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("role_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
	}
}
func (AccountRole) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("account_id", "role_id").Unique(),
	}
}
func (AccountRole) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("account", Account.Type).Ref("account_role_accounts").Field("account_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("role", Role.Type).Ref("account_role_roles").Field("role_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
