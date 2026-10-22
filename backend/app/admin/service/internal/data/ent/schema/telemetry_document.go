package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// TelemetryDocument is a projection and durable ES location, not a second task queue.
// Execution/retry/cancellation remain in SystemTask + Outbox. / M3-06。
type TelemetryDocument struct{ ent.Schema }

func (TelemetryDocument) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_telemetry_document"}}
}
func (TelemetryDocument) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").NotEmpty().MaxLen(64).Immutable(), field.Uint64("node_id").Positive().Immutable(),
		field.Enum("stream").Values("cdn-stat-minute", "cdn-node-metric").Immutable(),
		field.Bytes("document").NotEmpty().Sensitive(), field.String("sha256").NotEmpty(),
		field.Int64("revision").Positive().Default(1),
	}
}
