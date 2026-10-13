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

// Menu 遵循 M1-01 独立授权库约定。 / Menu belongs only to the license database.
type Menu struct{ ent.Schema }

func (Menu) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_menus", Checks: map[string]string{
		"lic_menus_id_positive":        "id > 0",
		"lic_menus_parent_id_positive": "parent_id > 0",
		"lic_menus_revision_positive":  "revision > 0",
	}}}
}
func (Menu) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Menu) Fields() []ent.Field {
	return []ent.Field{
		field.String("code").NotEmpty(),
		field.String("name").NotEmpty(),
		field.String("path").NotEmpty(),
		field.String("component").Default(""),
		field.Int32("sort_order").Default(0),
		field.Uint64("parent_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Optional().Nillable(),
		field.Uint64("revision").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Default(1),
	}
}
func (Menu) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("code").Unique(),
	}
}
func (Menu) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("parent", Menu.Type).Ref("menu_parents").Field("parent_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("menu_parents", Menu.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("permission_menu_menus", PermissionMenu.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
