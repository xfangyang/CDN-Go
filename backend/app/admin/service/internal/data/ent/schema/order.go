package schema

import (
	"encoding/json"

	business "cdn-go/pkg/entgo/mixin"
	"cdn-go/pkg/money"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type Order struct{ ent.Schema }

func (Order) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_order", Checks: map[string]string{
		"cdn_order_owner":           "user_id > 0 AND (reviewed_by IS NULL OR reviewed_by > 0)",
		"cdn_order_kind":            "type IN ('RECHARGE', 'PACKAGE_NEW', 'PACKAGE_RENEW', 'PACKAGE_CHANGE', 'UPGRADE_PACK', 'TRAFFIC_PACK', 'ADMIN_ASSIGN', 'RECEIVABLE')",
		"cdn_order_payment_method":  "currency = 'USDT' AND payment_method IN ('USDT_TRANSFER', 'BALANCE', 'NONE')",
		"cdn_order_status":          "status IN ('AWAITING_TRANSFER', 'PENDING_REVIEW', 'APPROVED', 'REJECTED', 'CANCELLED', 'PAID')",
		"cdn_order_amounts":         "original_amount >= 0 AND original_amount <> 'NaN' AND discount_amount >= 0 AND discount_amount <> 'NaN' AND payable_amount >= 0 AND payable_amount <> 'NaN' AND (received_amount IS NULL OR (received_amount >= 0 AND received_amount <> 'NaN'))",
		"cdn_order_hash_format":     "tx_hash IS NULL OR tx_hash ~ '^[0-9a-f]{64}$'",
		"cdn_order_payment_time":    "(status IN ('APPROVED', 'PAID')) = (paid_at IS NOT NULL)",
		"cdn_order_recharge_wallet": "(type = 'RECHARGE' AND payment_method = 'USDT_TRANSFER' AND network IS NOT NULL AND network = 'TRC20' AND wallet_snapshot_json IS NOT NULL AND jsonb_typeof(wallet_snapshot_json) = 'object') OR (type <> 'RECHARGE' AND payment_method <> 'USDT_TRANSFER' AND network IS NULL AND wallet_snapshot_json IS NULL)",
		"cdn_order_recharge_status": "(type = 'RECHARGE') = (status IN ('AWAITING_TRANSFER', 'PENDING_REVIEW', 'APPROVED', 'REJECTED', 'CANCELLED'))",
		"cdn_order_recharge_hash":   "(status IN ('PENDING_REVIEW', 'APPROVED', 'REJECTED')) = (tx_hash IS NOT NULL)",
		"cdn_order_recharge_price":  "type <> 'RECHARGE' OR (payable_amount > 0 AND original_amount = payable_amount AND discount_amount = 0)",
		"cdn_order_reviewed":        "(status IN ('APPROVED', 'REJECTED')) = (reviewed_by IS NOT NULL) AND (reviewed_by IS NULL) = (reviewed_at IS NULL)",
		"cdn_order_received_amount": "(status = 'APPROVED') = (received_amount IS NOT NULL) AND (received_amount IS NULL OR received_amount >= payable_amount)",
		"cdn_order_rejected_reason": "status <> 'REJECTED' OR length(trim(review_note)) > 0",
	}}}
}

func (Order) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (Order) Fields() []ent.Field {
	timestamptz := map[string]string{dialect.Postgres: "timestamptz"}
	return []ent.Field{
		field.String("order_no").NotEmpty().MaxLen(64).Unique().Immutable(),
		field.Uint64("user_id").Positive().Immutable(),
		field.Enum("type").Values("RECHARGE", "PACKAGE_NEW", "PACKAGE_RENEW", "PACKAGE_CHANGE", "UPGRADE_PACK", "TRAFFIC_PACK", "ADMIN_ASSIGN", "RECEIVABLE").Immutable(),
		field.Enum("status").Values("AWAITING_TRANSFER", "PENDING_REVIEW", "APPROVED", "REJECTED", "CANCELLED", "PAID"),
		field.Enum("payment_method").Values("USDT_TRANSFER", "BALANCE", "NONE").Immutable(),
		field.Enum("currency").Values("USDT").Default("USDT").Immutable(),
		financeAmountField("original_amount", false),
		financeAmountField("discount_amount", false),
		financeAmountField("payable_amount", false),
		field.JSON("snapshot_json", json.RawMessage{}).Default(json.RawMessage("{}")).Immutable(),
		field.String("remark").MaxLen(512).Default(""),
		field.Time("paid_at").SchemaType(timestamptz).Optional().Nillable(),
		field.Enum("network").Values("TRC20").Optional().Nillable().Immutable(),
		field.JSON("wallet_snapshot_json", json.RawMessage{}).Optional().Immutable(),
		field.String("tx_hash").MinLen(64).MaxLen(64).Optional().Nillable(),
		financeAmountField("received_amount", true),
		field.Uint64("reviewed_by").Positive().Optional().Nillable(),
		field.Time("reviewed_at").SchemaType(timestamptz).Optional().Nillable(),
		field.String("review_note").MaxLen(512).Default(""),
	}
}

func financeAmountField(name string, optional bool) ent.Field {
	builder := field.Other(name, money.Amount{}).SchemaType(map[string]string{
		dialect.Postgres: money.SQLType,
		dialect.SQLite:   "text",
	})
	if optional {
		builder.Optional().Nillable()
	}
	return builder
}

func (Order) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("network", "tx_hash").Unique().StorageKey("cdn_order_approved_transfer").
			Annotations(entsql.IndexWhere("status = 'APPROVED'")),
		index.Fields("user_id", "id"),
		index.Fields("type", "status", "id"),
		index.Fields("paid_at", "user_id").Annotations(entsql.IndexWhere("type = 'RECHARGE' AND status = 'APPROVED'")),
	}
}
