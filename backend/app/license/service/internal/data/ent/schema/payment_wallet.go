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

// PaymentWallet 遵循 M1-01 独立授权库约定。 / PaymentWallet belongs only to the license database.
type PaymentWallet struct{ ent.Schema }

func (PaymentWallet) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_payment_wallets", Checks: map[string]string{
		"lic_payment_wallets_currency_enum":     "currency IN ('USDT')",
		"lic_payment_wallets_network_enum":      "network IN ('TRC20')",
		"lic_payment_wallets_id_positive":       "id > 0",
		"lic_payment_wallets_revision_positive": "revision > 0",
	}}}
}
func (PaymentWallet) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (PaymentWallet) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty(),
		field.Enum("currency").Values("USDT").Default("USDT"),
		field.Enum("network").Values("TRC20").Default("TRC20"),
		field.String("address").NotEmpty(),
		field.Bool("enabled").Default(false),
		field.Uint64("revision").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Default(1),
	}
}
func (PaymentWallet) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("network", "address").Unique(),
	}
}
func (PaymentWallet) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("order_payment_wallets", Order.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
