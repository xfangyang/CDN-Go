package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

// Template 遵循 M1-01 独立授权库约定。 / Template belongs only to the license database.
type Template struct{ ent.Schema }

func (Template) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_templates", Checks: map[string]string{
		"lic_templates_snapshot_bounds":   "duration_days > 0 AND node_limit > 0 AND grace_days >= 0 AND offline_lease_hours > 0",
		"lic_templates_id_positive":       "id > 0",
		"lic_templates_revision_positive": "revision > 0",
	}}}
}
func (Template) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Template) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty(),
		field.Int32("duration_days").Positive(),
		field.Int32("node_limit").Positive(),
		field.Int32("grace_days").NonNegative().Default(7),
		field.Int32("offline_lease_hours").Positive().Default(72),
		field.JSON("features", []string{}).Default([]string{}),
		field.Bool("enabled").Default(true),
		field.Uint64("revision").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Default(1),
	}
}
func (Template) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("license_templates", License.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("store_package_templates", StorePackage.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("order_templates", Order.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
