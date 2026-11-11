package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type PaymentWallet struct{ ent.Schema }

func (PaymentWallet) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_payment_wallet", Checks: map[string]string{
		"cdn_payment_wallet_currency_network": "currency = 'USDT' AND network = 'TRC20'",
		"cdn_payment_wallet_address_shape":    "address ~ '^T[1-9A-HJ-NP-Za-km-z]{33}$'",
		"cdn_payment_wallet_revision":         "revision > 0",
	}}}
}

func (PaymentWallet) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (PaymentWallet) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty().MaxLen(200),
		field.Enum("currency").Values("USDT").Default("USDT").Immutable(),
		field.Enum("network").Values("TRC20").Default("TRC20").Immutable(),
		field.String("address").MinLen(34).MaxLen(34),
		field.Bool("enabled").Default(false),
		field.Uint64("revision").Positive().Default(1),
	}
}

func (PaymentWallet) Indexes() []ent.Index {
	return []ent.Index{index.Fields("enabled", "id")}
}
