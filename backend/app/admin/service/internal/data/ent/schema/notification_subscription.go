package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// NotificationSubscription persists M2-04 system data. / 系统层数据不使用租户隐私过滤。
type NotificationSubscription struct{ ent.Schema }

func (NotificationSubscription) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_notification_subscription"}}
}
func (NotificationSubscription) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (NotificationSubscription) Fields() []ent.Field {
	return []ent.Field{field.Uint64("user_id").Positive(), field.Enum("message_type").Values("PACKAGE_EXPIRY", "TRAFFIC_EXHAUSTED", "PROTECTION_SWITCH", "BANDWIDTH_EXCEEDED", "CONNECTION_EXCEEDED", "CERT_EXPIRY"), field.Bool("email_enabled").Default(false), field.Bool("sms_enabled").Default(false), field.Uint64("revision").Default(1), field.Uint64("email_generation").Default(1), field.Uint64("sms_generation").Default(1)}
}
func (NotificationSubscription) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id", "message_type").Unique()}
}
