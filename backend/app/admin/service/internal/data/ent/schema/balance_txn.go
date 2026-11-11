package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type BalanceTxn struct{ ent.Schema }

func (BalanceTxn) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_balance_txn", Checks: map[string]string{
		"cdn_balance_txn_owner":             "user_id > 0 AND operator_id > 0",
		"cdn_balance_txn_amount_finite":     "amount <> 'NaN'",
		"cdn_balance_txn_amount_sign":       "(type IN ('RECHARGE', 'ADMIN_CREDIT', 'REFUND') AND amount > 0) OR (type IN ('ADMIN_DEBIT', 'PURCHASE') AND amount < 0)",
		"cdn_balance_txn_order_reference":   "(type IN ('RECHARGE', 'PURCHASE', 'REFUND')) = (order_id IS NOT NULL)",
		"cdn_balance_txn_adjustment_reason": "type NOT IN ('ADMIN_CREDIT', 'ADMIN_DEBIT') OR length(trim(remark)) > 0",
	}}}
}

func (BalanceTxn) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (BalanceTxn) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		financeAmountField("amount", false),
		field.Enum("type").Values("RECHARGE", "ADMIN_CREDIT", "ADMIN_DEBIT", "PURCHASE", "REFUND").Immutable(),
		field.Uint64("order_id").Positive().Optional().Nillable().Immutable(),
		field.String("idempotency_key").NotEmpty().MaxLen(128).Unique().Immutable(),
		field.String("remark").MaxLen(512).Default("").Immutable(),
		field.Uint64("operator_id").Positive().Immutable(),
	}
}

func (BalanceTxn) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("order", Order.Type).Field("order_id").Unique().Immutable().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}

func (BalanceTxn) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "id"),
		index.Fields("order_id"),
		index.Fields("order_id").Unique().StorageKey("cdn_balance_txn_recharge_order").
			Annotations(entsql.IndexWhere("type = 'RECHARGE'")),
	}
}
