package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// CustomerProfile is distinct from the shared GoWind identity. / 客户资料不带租户隐私豁免。
type CustomerProfile struct{ ent.Schema }

func (CustomerProfile) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_customer_profile", Checks: map[string]string{"cdn_customer_profile_revision_positive": "revision > 0"}}}
}
func (CustomerProfile) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}, business.UserID{}}
}
func (CustomerProfile) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_group_id").Positive(),
		field.Enum("status").Values("ACTIVE", "DISABLED").Default("ACTIVE"),
		field.String("remark").Default(""),
		field.Time("email_verified_at").Optional().Nillable(),
		field.Uint64("revision").Default(1),
	}
}
func (CustomerProfile) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id").Unique(), index.Fields("user_group_id"), index.Fields("status")}
}
