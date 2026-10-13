package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

// Customer 遵循 M1-01 独立授权库约定。 / Customer belongs only to the license database.
type Customer struct{ ent.Schema }

func (Customer) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_customers", Checks: map[string]string{
		"lic_customers_id_positive":       "id > 0",
		"lic_customers_revision_positive": "revision > 0",
	}}}
}
func (Customer) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Customer) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty(),
		field.String("email").Optional().Nillable(),
		field.String("notes").Default(""),
		field.Uint64("revision").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Default(1),
	}
}
func (Customer) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("store_account_customers", StoreAccount.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("license_customers", License.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("change_log_customers", ChangeLog.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("order_customers", Order.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
