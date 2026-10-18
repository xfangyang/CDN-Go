package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type CDNSetting struct{ ent.Schema }

func (CDNSetting) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_setting", Checks: map[string]string{"cdn_setting_revision_positive": "revision > 0"}}}
}
func (CDNSetting) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (CDNSetting) Fields() []ent.Field {
	return []ent.Field{field.String("section"), field.String("key"), field.JSON("value_json", map[string]any{}), field.String("secret_ciphertext").Optional().Nillable().Sensitive(), field.Uint64("revision").Default(1)}
}
func (CDNSetting) Indexes() []ent.Index { return []ent.Index{index.Fields("section", "key").Unique()} }
