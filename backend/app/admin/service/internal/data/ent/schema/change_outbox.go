package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ChangeOutbox is committed with the business edit, merged into the existing task queue. / 不另建任务状态机。
type ChangeOutbox struct{ ent.Schema }

func (ChangeOutbox) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_change_outbox"}}
}
func (ChangeOutbox) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (ChangeOutbox) Fields() []ent.Field {
	return []ent.Field{
		field.String("resource_type").NotEmpty(), field.String("resource_id").NotEmpty(), field.String("reason").NotEmpty(),
		field.JSON("node_ids", []uint64{}), field.Time("merged_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
		field.JSON("task_ids", []uint64{}).Optional(),
	}
}
func (ChangeOutbox) Indexes() []ent.Index {
	return []ent.Index{index.Fields("merged_at", "created_at")}
}
