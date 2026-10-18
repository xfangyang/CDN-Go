package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// CDNMessage persists M2-04 system data. / 系统层数据不使用租户隐私过滤。
type CDNMessage struct{ ent.Schema }

func (CDNMessage) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_message"}}
}
func (CDNMessage) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (CDNMessage) Fields() []ent.Field {
	return []ent.Field{field.Uint64("user_id").Positive(), field.String("event_key").NotEmpty(), field.String("type").NotEmpty(), field.String("title").NotEmpty(), field.String("content"), field.Uint64("user_package_id").Optional().Nillable(), field.Uint64("site_id").Optional().Nillable(), field.Time("read_at").Optional().Nillable()}
}
func (CDNMessage) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id", "event_key").Unique(), index.Fields("user_id", "created_at")}
}
