package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"cdn-go/pkg/money"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type UserPackageTerm struct{ ent.Schema }

func (UserPackageTerm) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_user_package_term", Checks: map[string]string{
		"cdn_user_package_term_identity": "user_package_id > 0 AND order_id > 0",
		"cdn_user_package_term_source":   "source IN ('NEW', 'RENEW', 'CHANGE', 'ADMIN')",
		"cdn_user_package_term_times":    "ends_at > starts_at AND (closed_at IS NULL OR closed_at <= ends_at)",
		"cdn_user_package_term_amount":   "amount >= 0 AND amount <> 'NaN' AND (source <> 'ADMIN' OR amount = 0)",
	}}}
}

func (UserPackageTerm) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (UserPackageTerm) Fields() []ent.Field {
	timestamptz := map[string]string{dialect.Postgres: "timestamptz"}
	return []ent.Field{
		field.Uint64("user_package_id").Positive().Immutable(),
		field.Uint64("order_id").Positive().Immutable(),
		field.Enum("source").Values("NEW", "RENEW", "CHANGE", "ADMIN").Immutable(),
		field.Time("starts_at").SchemaType(timestamptz).Immutable(),
		field.Time("ends_at").SchemaType(timestamptz).Immutable(),
		field.Other("amount", money.Amount{}).SchemaType(map[string]string{
			dialect.Postgres: money.SQLType, dialect.SQLite: "text",
		}).Immutable(),
		field.Time("closed_at").SchemaType(timestamptz).Optional().Nillable(),
	}
}

func (UserPackageTerm) Edges() []ent.Edge {
	restrict := entsql.OnDelete(entsql.Restrict)
	return []ent.Edge{
		edge.To("user_package", UserPackage.Type).Field("user_package_id").Required().Unique().Immutable().Annotations(restrict),
		edge.To("order", Order.Type).Field("order_id").Required().Unique().Immutable().Annotations(restrict),
	}
}

func (UserPackageTerm) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_package_id", "ends_at", "id"),
		index.Fields("order_id").Unique(),
	}
}
