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

// Outbox 遵循 M1-01 独立授权库约定。 / Outbox belongs only to the license database.
type Outbox struct{ ent.Schema }

func (Outbox) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_outbox", Checks: map[string]string{
		"lic_outbox_status_enum":               "status IN ('PENDING', 'RUNNING', 'RETRY', 'SUCCEEDED', 'FAILED', 'CANCELLED')",
		"lic_outbox_payload_ciphertext_format": "payload_ciphertext IS NULL OR payload_ciphertext ~ '^enc:v1:[A-Za-z0-9_-]{1,64}:[A-Za-z0-9_-]+$'",
		"lic_outbox_id_positive":               "id > 0",
		"lic_outbox_attempts_nonnegative":      "attempts >= 0",
	}}}
}
func (Outbox) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Outbox) Fields() []ent.Field {
	return []ent.Field{
		field.String("topic").NotEmpty(),
		field.String("deduplication_key").NotEmpty(),
		field.String("payload_ciphertext").NotEmpty().Sensitive(),
		field.Enum("status").Values("PENDING", "RUNNING", "RETRY", "SUCCEEDED", "FAILED", "CANCELLED").Default("PENDING"),
		field.Int32("attempts").NonNegative().Default(0),
		field.Time("next_attempt_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("expires_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.String("last_error").Default(""),
	}
}
func (Outbox) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("deduplication_key").Unique(),
		index.Fields("status", "next_attempt_at"),
	}
}
