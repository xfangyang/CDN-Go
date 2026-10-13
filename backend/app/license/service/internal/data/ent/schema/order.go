package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"cdn-go/pkg/money"
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Order 遵循 M1-01 独立授权库约定。 / Order belongs only to the license database.
type Order struct{ ent.Schema }

func (Order) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_orders", Checks: map[string]string{
		"lic_orders_kind_enum":                  "kind IN ('PURCHASE', 'RENEWAL')",
		"lic_orders_status_enum":                "status IN ('AWAITING_TRANSFER', 'PENDING_REVIEW', 'APPROVED', 'REJECTED', 'CANCELLED')",
		"lic_orders_currency_enum":              "currency IN ('USDT')",
		"lic_orders_network_enum":               "network IN ('TRC20')",
		"lic_orders_snapshot_bounds":            "duration_days > 0 AND node_limit > 0 AND grace_days >= 0 AND offline_lease_hours > 0",
		"lic_orders_id_positive":                "id > 0",
		"lic_orders_amounts_nonnegative":        "amount_due >= 0 AND (amount_received IS NULL OR amount_received >= 0)",
		"lic_orders_hash_format":                "transaction_hash IS NULL OR transaction_hash ~ '^[0-9a-f]{64}$'",
		"lic_orders_review_hash":                "status NOT IN ('PENDING_REVIEW', 'APPROVED') OR transaction_hash IS NOT NULL",
		"lic_orders_approved_result":            "status <> 'APPROVED' OR (license_id IS NOT NULL AND reviewer_id IS NOT NULL AND reviewed_at IS NOT NULL AND amount_received IS NOT NULL AND amount_received >= amount_due)",
		"lic_orders_rejected_reason":            "status <> 'REJECTED' OR length(trim(reason)) > 0",
		"lic_orders_customer_id_positive":       "customer_id > 0",
		"lic_orders_store_package_id_positive":  "store_package_id > 0",
		"lic_orders_template_id_positive":       "template_id > 0",
		"lic_orders_payment_wallet_id_positive": "payment_wallet_id > 0",
		"lic_orders_license_id_positive":        "license_id > 0",
		"lic_orders_reviewer_id_positive":       "reviewer_id > 0",
	}}}
}
func (Order) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Order) Fields() []ent.Field {
	return []ent.Field{
		field.String("number").NotEmpty(),
		field.Enum("kind").Values("PURCHASE", "RENEWAL"),
		field.Enum("status").Values("AWAITING_TRANSFER", "PENDING_REVIEW", "APPROVED", "REJECTED", "CANCELLED").Default("AWAITING_TRANSFER"),
		field.Int32("duration_days").Positive(),
		field.Int32("node_limit").Positive(),
		field.Int32("grace_days").NonNegative().Default(7),
		field.Int32("offline_lease_hours").Positive().Default(72),
		field.JSON("features", []string{}).Default([]string{}),
		field.Enum("currency").Values("USDT").Default("USDT"),
		field.Enum("network").Values("TRC20").Default("TRC20"),
		field.String("wallet_address").NotEmpty(),
		money.EntField("amount_due", false),
		money.EntField("amount_received", true),
		field.String("transaction_hash").Optional().Nillable(),
		field.String("reason").Default(""),
		field.Time("reviewed_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.Time("expires_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Uint64("customer_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("store_package_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("template_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("payment_wallet_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("license_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Optional().Nillable(),
		field.Uint64("reviewer_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Optional().Nillable(),
	}
}
func (Order) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("number").Unique(),
		index.Fields("network", "transaction_hash").Unique().Annotations(entsql.IndexWhere("status = 'APPROVED'")),
		index.Fields("customer_id", "created_at"),
		index.Fields("status", "expires_at"),
	}
}
func (Order) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("customer", Customer.Type).Ref("order_customers").Field("customer_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("store_package", StorePackage.Type).Ref("order_store_packages").Field("store_package_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("template", Template.Type).Ref("order_templates").Field("template_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("payment_wallet", PaymentWallet.Type).Ref("order_payment_wallets").Field("payment_wallet_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("license", License.Type).Ref("order_licenses").Field("license_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("reviewer", Account.Type).Ref("order_reviewers").Field("reviewer_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("activation_code_orders", ActivationCode.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
