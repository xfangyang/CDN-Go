package schema

import (
	"encoding/json"

	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SiteDefault is one 默认设置 template for new sites. A new site copies the
// most specific template (USER, then AREA, then GLOBAL); later edits to the
// template never touch existing sites. / R-SITE-02, §8.7
type SiteDefault struct{ ent.Schema }

func (SiteDefault) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "cdn_site_default", Checks: map[string]string{
			"cdn_site_default_scope_id": "((scope = 'GLOBAL' AND scope_id = 0) OR (scope <> 'GLOBAL' AND scope_id > 0))",
		}},
	}
}
func (SiteDefault) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (SiteDefault) Fields() []ent.Field {
	return []ent.Field{
		field.Enum("scope").Values("GLOBAL", "AREA", "USER").Immutable(),
		// 0 for GLOBAL, the area ID for AREA, the user ID for USER.
		field.Uint64("scope_id").Immutable(),
		// protojson of the template subset of cdn.service.v1.Site.
		field.JSON("settings", json.RawMessage{}).Default(json.RawMessage("{}")),
	}
}
func (SiteDefault) Indexes() []ent.Index {
	return []ent.Index{index.Fields("scope", "scope_id").Unique()}
}
