package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	businessMixin "cdn-go/pkg/entgo/mixin"
)

// IdempotencyRecord 与业务变更在同一事务中保存。 / IdempotencyRecord is stored in the same transaction as business changes.
type IdempotencyRecord struct{ ent.Schema }

func (IdempotencyRecord) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_idempotency_records"}}
}
func (IdempotencyRecord) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (IdempotencyRecord) Fields() []ent.Field {
	return []ent.Field{
		field.String("service").NotEmpty(),
		field.String("identity_kind").NotEmpty(),
		field.Uint64("identity_id").Positive().SchemaType(map[string]string{dialect.Postgres: "bigint"}),
		field.String("key_hash").MaxLen(64).NotEmpty(),
		field.String("fingerprint").MaxLen(64).NotEmpty(),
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
