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

// RolePermission 遵循 M1-01 独立授权库约定。 / RolePermission belongs only to the license database.
type RolePermission struct{ ent.Schema }

func (RolePermission) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_role_permissions", Checks: map[string]string{
		"lic_role_permissions_id_positive":            "id > 0",
		"lic_role_permissions_role_id_positive":       "role_id > 0",
		"lic_role_permissions_permission_id_positive": "permission_id > 0",
	}}}
}
func (RolePermission) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (RolePermission) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("role_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("permission_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
	}
}
func (RolePermission) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("role_id", "permission_id").Unique(),
	}
}
func (RolePermission) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("role", Role.Type).Ref("role_permission_roles").Field("role_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("permission", Permission.Type).Ref("role_permission_permissions").Field("permission_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
