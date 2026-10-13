package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// API 遵循 M1-01 独立授权库约定。 / API belongs only to the license database.
type API struct{ ent.Schema }

func (API) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_apis", Checks: map[string]string{
		"lic_apis_portal_enum": "portal IN ('admin', 'user', 'open', 'agent', 'public')",
		"lic_apis_id_positive": "id > 0",
	}}}
}
func (API) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (API) Fields() []ent.Field {
	return []ent.Field{
		field.String("method").NotEmpty(),
		field.String("path").NotEmpty(),
		field.String("operation").NotEmpty(),
		field.Enum("portal").Values("admin", "user", "open", "agent", "public"),
		field.Bool("public").Default(false),
	}
}
func (API) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("method", "path").Unique(),
	}
}
func (API) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("permission_api_apis", PermissionAPI.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
