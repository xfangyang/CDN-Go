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

// ResourceLimit stores explicit leaf overrides only. / R-CFG-01.
type ResourceLimit struct{ ent.Schema }

func (ResourceLimit) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_resource_limit", Checks: map[string]string{"cdn_resource_limit_scope_valid": "((scope = 'GLOBAL' AND scope_id = 0) OR (scope <> 'GLOBAL' AND scope_id > 0))", "cdn_resource_limit_revision_positive": "revision > 0"}}}
}
func (ResourceLimit) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (ResourceLimit) Fields() []ent.Field {
	return []ent.Field{
		field.Enum("scope").Values("GLOBAL", "AREA"), field.Uint64("scope_id"), field.JSON("values_json", map[string]json.RawMessage{}), field.Uint64("revision").Default(1), field.Uint32("updated_by").Default(0),
	}
}
func (ResourceLimit) Indexes() []ent.Index {
	return []ent.Index{index.Fields("scope", "scope_id").Unique()}
}
