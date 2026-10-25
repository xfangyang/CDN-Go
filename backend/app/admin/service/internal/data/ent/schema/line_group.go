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

type LineGroup struct{ ent.Schema }

func (LineGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_line_group", Checks: map[string]string{"cdn_line_group_revision_positive": "revision > 0"}}}
}
func (LineGroup) Edges() []ent.Edge {
	return []ent.Edge{edge.To("area", Area.Type).Field("area_id").Unique().Required()}
}
func (LineGroup) Indexes() []ent.Index { return []ent.Index{index.Fields("area_id")} }
func (LineGroup) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (LineGroup) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty().MaxLen(128),
		field.Uint64("area_id").Positive(),
		field.String("resolve_label").NotEmpty().MaxLen(63).Unique().Immutable(),
		field.Uint64("l2_config_id").Default(0),
		field.Uint32("sort").Default(0),
		field.String("remark").Default(""),
		field.Uint64("revision").Default(1),
	}
}
