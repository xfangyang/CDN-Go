package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"encoding/json"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ScopedSetting stores explicit leaf overrides only. / R-CFG-01.
type ScopedSetting struct{ ent.Schema }

func (ScopedSetting) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_scoped_setting", Checks: map[string]string{"cdn_scoped_setting_scope_valid": "((scope = 'GLOBAL' AND scope_id = 0) OR (scope <> 'GLOBAL' AND scope_id > 0))", "cdn_scoped_setting_revision_positive": "revision > 0"}}}
}
func (ScopedSetting) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (ScopedSetting) Fields() []ent.Field {
	return []ent.Field{field.Enum("category").Values("NGINX", "ERROR_PAGE", "FIREWALL_CC", "FIREWALL_WAF"),
		field.Enum("scope").Values("GLOBAL", "AREA", "NODE"), field.Uint64("scope_id"), field.JSON("values_json", map[string]json.RawMessage{}), field.Uint64("revision").Default(1), field.Uint32("updated_by").Default(0),
	}
}
func (ScopedSetting) Indexes() []ent.Index {
	return []ent.Index{index.Fields("category", "scope", "scope_id").Unique()}
}
