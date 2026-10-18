package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Outbox stores encrypted delivery content; queues only carry IDs. / 可靠邮件不依赖请求生命周期。
type Outbox struct{ ent.Schema }

func (Outbox) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_outbox", Checks: map[string]string{"cdn_outbox_attempts_nonnegative": "attempts >= 0"}}}
}
func (Outbox) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}} }
func (Outbox) Fields() []ent.Field {
	return []ent.Field{
		field.String("type").Default("MAIL"), field.String("event_key").NotEmpty().Unique(), field.String("payload_ciphertext").Sensitive(),
		field.Enum("status").Values("PENDING", "RUNNING", "RETRY", "SUCCEEDED", "FAILED", "CANCELLED").Default("PENDING"),
		field.Int32("attempts").Default(0), field.Time("next_attempt_at"), field.Time("first_failed_at").Optional().Nillable(), field.Time("lease_until").Optional().Nillable(), field.Time("expires_at").Optional().Nillable(), field.Time("completed_at").Optional().Nillable(), field.String("last_error").Default(""), field.Uint64("revision").Default(1),
	}
}
func (Outbox) Indexes() []ent.Index { return []ent.Index{index.Fields("status", "next_attempt_at")} }
