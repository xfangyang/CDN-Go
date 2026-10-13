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

// Role 遵循 M1-01 独立授权库约定。 / Role belongs only to the license database.
type Role struct{ ent.Schema }

func (Role) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_roles", Checks: map[string]string{
		"lic_roles_id_positive":       "id > 0",
		"lic_roles_revision_positive": "revision > 0",
	}}}
}
func (Role) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Role) Fields() []ent.Field {
	return []ent.Field{
		field.String("code").NotEmpty(),
		field.String("name").NotEmpty(),
		field.String("description").Default(""),
		field.Uint64("revision").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Default(1),
	}
}
func (Role) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("code").Unique(),
	}
}
func (Role) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("account_role_roles", AccountRole.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("role_permission_roles", RolePermission.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
