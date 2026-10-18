package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Announcement persists M2-04 system data. / 系统层数据不使用租户隐私过滤。
type Announcement struct{ ent.Schema }

func (Announcement) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_announcement"}}
}
func (Announcement) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (Announcement) Fields() []ent.Field {
	return []ent.Field{field.String("title").NotEmpty().MaxLen(200), field.String("content").NotEmpty(), field.String("link").Default(""), field.Bool("popup").Default(false), field.Enum("style").Values("INFO", "SUCCESS", "WARNING", "ERROR").Default("INFO"), field.Bool("visible").Default(false), field.Int32("sort").Default(0), field.Uint64("revision").Default(1)}
}
func (Announcement) Indexes() []ent.Index { return []ent.Index{index.Fields("visible", "sort")} }
