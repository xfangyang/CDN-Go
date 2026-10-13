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

// PermissionAPI 遵循 M1-01 独立授权库约定。 / PermissionAPI belongs only to the license database.
type PermissionAPI struct{ ent.Schema }

func (PermissionAPI) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_permission_apis", Checks: map[string]string{
		"lic_permission_apis_id_positive":            "id > 0",
		"lic_permission_apis_permission_id_positive": "permission_id > 0",
		"lic_permission_apis_api_id_positive":        "api_id > 0",
	}}}
}
func (PermissionAPI) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (PermissionAPI) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("permission_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("api_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
	}
}
func (PermissionAPI) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("permission_id", "api_id").Unique(),
	}
}
func (PermissionAPI) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("permission", Permission.Type).Ref("permission_api_permissions").Field("permission_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("api", API.Type).Ref("permission_api_apis").Field("api_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
