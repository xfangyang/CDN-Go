package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Permission 遵循 M1-01 独立授权库约定。 / Permission belongs only to the license database.
type Permission struct{ ent.Schema }

func (Permission) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_permissions", Checks: map[string]string{
		"lic_permissions_id_positive":       "id > 0",
		"lic_permissions_revision_positive": "revision > 0",
	}}}
}
func (Permission) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Permission) Fields() []ent.Field {
	return []ent.Field{
		field.String("code").NotEmpty(),
		field.String("name").NotEmpty(),
		field.Uint64("revision").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Default(1),
	}
}
func (Permission) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("code").Unique(),
	}
}
func (Permission) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("role_permission_permissions", RolePermission.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("permission_api_permissions", PermissionAPI.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("permission_menu_permissions", PermissionMenu.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
