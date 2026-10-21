package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// NodeTask extends the single outbox lifecycle with a node owner and encrypted result. / 状态和租约只在 outbox。
type NodeTask struct{ ent.Schema }

func (NodeTask) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node_task", Checks: map[string]string{"cdn_node_task_identity": "id = outbox_id", "cdn_node_task_result_revision": "result_revision >= 0"}}}
}
func (NodeTask) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (NodeTask) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("node_id").Positive(), field.Uint64("outbox_id").Positive().Unique(), field.String("type").NotEmpty(),
		field.String("result_ciphertext").Sensitive().Optional(), field.String("result_hash").Sensitive().Optional(), field.Uint64("result_revision").Default(0),
	}
}
func (NodeTask) Indexes() []ent.Index { return []ent.Index{index.Fields("node_id", "id")} }
