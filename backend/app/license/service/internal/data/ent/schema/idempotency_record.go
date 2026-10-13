package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// IdempotencyRecord 遵循 M1-01 独立授权库约定。 / IdempotencyRecord belongs only to the license database.
type IdempotencyRecord struct{ ent.Schema }

func (IdempotencyRecord) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_idempotency_records", Checks: map[string]string{
		"lic_idempotency_records_identity_positive": "identity_id > 0",
		"lic_idempotency_records_id_positive":       "id > 0",
	}}}
}
func (IdempotencyRecord) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (IdempotencyRecord) Fields() []ent.Field {
	return []ent.Field{
		field.String("service").NotEmpty(),
		field.String("identity_kind").NotEmpty(),
		field.Uint64("identity_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.String("key_hash").NotEmpty().MaxLen(64),
		field.String("fingerprint").NotEmpty().MaxLen(64),
		field.Bytes("result"),
		field.String("writer_xid").NotEmpty(),
		field.Time("expires_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}
func (IdempotencyRecord) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("service", "identity_kind", "identity_id", "key_hash").Unique(),
		index.Fields("expires_at"),
	}
}
