package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// NotificationTask persists M2-04 system data. / 系统层数据不使用租户隐私过滤。
type NotificationTask struct{ ent.Schema }

func (NotificationTask) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_notification_task"}}
}
func (NotificationTask) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (NotificationTask) Fields() []ent.Field {
	return []ent.Field{field.String("event_key").NotEmpty(), field.Uint64("user_id").Optional().Nillable(), field.String("message_type").NotEmpty(), field.String("channel").NotEmpty(), field.String("target_masked").Default(""), field.String("title").Default(""), field.Uint64("outbox_id").Unique()}
}
func (NotificationTask) Indexes() []ent.Index {
	return []ent.Index{index.Fields("event_key", "channel", "user_id").Unique(), index.Fields("user_id", "created_at")}
}
