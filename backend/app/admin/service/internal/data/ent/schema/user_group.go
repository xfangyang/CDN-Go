package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type UserGroup struct{ ent.Schema }

func (UserGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_user_group", Checks: map[string]string{"cdn_user_group_revision_positive": "revision > 0"}}}
}
func (UserGroup) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (UserGroup) Fields() []ent.Field {
	return []ent.Field{field.String("name").NotEmpty().MaxLen(100), field.Bool("is_default").Default(false), field.String("remark").Default(""), field.Uint64("revision").Default(1)}
}
func (UserGroup) Indexes() []ent.Index {
	return []ent.Index{index.Fields("name").Unique(), index.Fields("is_default").Unique().Annotations(entsql.IndexWhere("is_default"))}
}
