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

// SystemTask adds execution metadata to the single authoritative outbox lifecycle.
// ID equals outbox_id; payload and state are never duplicated or exposed by generic CRUD.
type SystemTask struct{ ent.Schema }

func (SystemTask) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_system_task", Checks: map[string]string{"cdn_system_task_identity": "id = outbox_id", "cdn_system_task_failures_nonnegative": "failures >= 0"}}}
}
func (SystemTask) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (SystemTask) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("outbox_id").Unique(), field.String("idempotency_key").NotEmpty().Unique(),
		field.String("name").NotEmpty(), field.String("type").NotEmpty(), field.String("resource_type").Default(""), field.String("resource_id").Default(""),
		field.JSON("depends_on", []uint64{}).Default([]uint64{}), field.Int32("priority").Default(0),
		field.Time("started_at").Optional().Nillable(), field.Time("cancel_requested_at").Optional().Nillable(),
		field.Bool("failure_alert").Default(false), field.Int32("failures").Default(0),
		field.Time("license_wait_started_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
		field.Int64("license_wait_nanoseconds").NonNegative().Default(0),
	}
}
func (SystemTask) Indexes() []ent.Index {
	return []ent.Index{index.Fields("priority", "id"), index.Fields("type", "created_at")}
}
func (SystemTask) Edges() []ent.Edge {
	return []ent.Edge{edge.To("outbox", Outbox.Type).Field("outbox_id").Unique().Required()}
}
