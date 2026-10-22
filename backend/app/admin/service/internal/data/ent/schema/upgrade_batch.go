package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type UpgradeBatch struct{ ent.Schema }

func (UpgradeBatch) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node_upgrade_batch", Checks: map[string]string{
		"cdn_node_upgrade_batch_bounds": "target_count > 0 AND batch_size BETWEEN 1 AND 20 AND agent_size > 0",
		"cdn_node_upgrade_batch_status": "status IN ('PENDING','UPGRADING','OBSERVING','STOPPING','SUCCEEDED','FAILED','CANCELLED')",
	}}}
}
func (UpgradeBatch) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (UpgradeBatch) Fields() []ent.Field {
	return []ent.Field{
		field.String("request_id").NotEmpty().Immutable(),
		field.String("version").NotEmpty().Immutable(), field.String("minimum_version").NotEmpty().Immutable(),
		field.String("manifest_sha256").NotEmpty().Immutable(), field.String("agent_name").NotEmpty().Immutable(),
		field.String("agent_sha256").NotEmpty().Immutable(), field.Int64("agent_size").Positive().Immutable(),
		field.Int("target_count").Positive().Immutable(), field.Int("batch_size").Positive().Immutable(),
		field.String("status").Default("PENDING"), field.String("last_error").Default(""), field.Uint64("task_id").Default(0),
		field.Time("canary_healthy_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
		field.Time("completed_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
	}
}
func (UpgradeBatch) Indexes() []ent.Index {
	return []ent.Index{index.Fields("request_id").Unique(), index.Fields("status", "id")}
}
