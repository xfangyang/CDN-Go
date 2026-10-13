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

// PermissionMenu 遵循 M1-01 独立授权库约定。 / PermissionMenu belongs only to the license database.
type PermissionMenu struct{ ent.Schema }

func (PermissionMenu) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_permission_menus", Checks: map[string]string{
		"lic_permission_menus_id_positive":            "id > 0",
		"lic_permission_menus_permission_id_positive": "permission_id > 0",
		"lic_permission_menus_menu_id_positive":       "menu_id > 0",
	}}}
}
func (PermissionMenu) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (PermissionMenu) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("permission_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("menu_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
	}
}
func (PermissionMenu) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("permission_id", "menu_id").Unique(),
	}
}
func (PermissionMenu) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("permission", Permission.Type).Ref("permission_menu_permissions").Field("permission_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("menu", Menu.Type).Ref("permission_menu_menus").Field("menu_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
