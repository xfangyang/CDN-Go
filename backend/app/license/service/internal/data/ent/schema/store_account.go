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

// StoreAccount 遵循 M1-01 独立授权库约定。 / StoreAccount belongs only to the license database.
type StoreAccount struct{ ent.Schema }

func (StoreAccount) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_store_accounts", Checks: map[string]string{
		"lic_store_accounts_id_positive":          "id > 0",
		"lic_store_accounts_account_id_positive":  "account_id > 0",
		"lic_store_accounts_customer_id_positive": "customer_id > 0",
	}}}
}
func (StoreAccount) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (StoreAccount) Fields() []ent.Field {
	return []ent.Field{
		field.String("email").NotEmpty(),
		field.Time("email_verified_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.Uint64("account_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("customer_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
	}
}
func (StoreAccount) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("account_id").Unique(),
		index.Fields("customer_id").Unique(),
		index.Fields("email").Unique(),
	}
}
func (StoreAccount) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("account", Account.Type).Ref("store_account_accounts").Field("account_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("customer", Customer.Type).Ref("store_account_customers").Field("customer_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
