package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"cdn-go/pkg/money"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type Receivable struct{ ent.Schema }

func (Receivable) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_receivable", Checks: map[string]string{
		"cdn_receivable_owner":   "(user_id BETWEEN 1 AND 4294967295)",
		"cdn_receivable_creator": "(created_by BETWEEN 1 AND 4294967295)",
		"cdn_receivable_amount":  "(CAST(amount AS numeric) > 0 AND amount NOT IN ('NaN', 'Infinity', '-Infinity'))",
		"cdn_receivable_source":  "(source = 'MANUAL')",
		"cdn_receivable_remark":  "(length(remark) <= 512)",
		"cdn_receivable_settlement": `((settled_at IS NULL AND settled_by IS NULL AND settlement_note IS NULL)
			OR (settled_at IS NOT NULL AND settled_by IS NOT NULL AND settled_by BETWEEN 1 AND 4294967295
				AND settlement_note IS NOT NULL AND length(trim(settlement_note)) > 0 AND length(settlement_note) <= 512))`,
	}}}
}

func (Receivable) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (Receivable) Fields() []ent.Field {
	timestamptz := map[string]string{dialect.Postgres: "timestamptz"}
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.Other("amount", money.Amount{}).SchemaType(map[string]string{dialect.Postgres: money.SQLType, dialect.SQLite: "text"}).Immutable(),
		field.Time("due_at").SchemaType(timestamptz).Immutable(),
		field.Time("settled_at").SchemaType(timestamptz).Optional().Nillable(),
		field.Enum("source").Values("MANUAL").Default("MANUAL").Immutable(),
		field.String("remark").MaxRuneLen(512).Default("").Immutable(),
		field.Uint32("created_by").Positive().Immutable(),
		field.Uint32("settled_by").Positive().Optional().Nillable(),
		field.String("settlement_note").MaxRuneLen(512).Optional().Nillable(),
	}
}

func (Receivable) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("due_at", "user_id").Annotations(entsql.IndexWhere("settled_at IS NULL")),
		index.Fields("user_id", "id"),
	}
}
