package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type UpgradeTarget struct{ ent.Schema }

func (UpgradeTarget) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node_upgrade_target", Checks: map[string]string{
		"cdn_node_upgrade_target_bounds": "batch_id > 0 AND node_id > 0 AND position >= 0 AND batch_number >= 0",
		"cdn_node_upgrade_target_status": "status IN ('PENDING','QUEUED','RUNNING','HEALTHY','ROLLBACK_PENDING','ROLLED_BACK','SUCCEEDED','FAILED','CANCELLED')",
	}}}
}
func (UpgradeTarget) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (UpgradeTarget) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("batch_id").Positive().Immutable(), field.Uint64("node_id").Positive().Immutable(),
		field.Int("position").NonNegative().Immutable(), field.Int("batch_number").NonNegative().Immutable(),
		field.String("source_version").NotEmpty().Immutable(), field.String("status").Default("PENDING"),
		field.Uint64("task_id").Default(0), field.Uint64("task_revision").Default(0),
		field.String("last_error").Default(""), field.String("rollback_version").Default(""),
		field.Time("started_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
		field.Time("healthy_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
		field.Time("reported_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
	}
}
func (UpgradeTarget) Indexes() []ent.Index {
	return []ent.Index{index.Fields("batch_id", "node_id").Unique(), index.Fields("batch_id", "position").Unique(), index.Fields("node_id", "status"), index.Fields("task_id")}
}
