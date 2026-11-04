package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Area persists M3-01 node inventory. / 节点控制面业务数据。
type Area struct{ ent.Schema }

func (Area) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_area", Checks: map[string]string{"cdn_area_revision_positive": "revision > 0", "cdn_area_probe_port_valid": "l2_probe_port BETWEEN 1 AND 65535"}}}
}
func (Area) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}} }
func (Area) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty().MaxLen(100),
		field.Bool("enabled").Default(true),
		field.Uint32("l2_probe_port").Default(80),
		field.Bool("is_overseas").Default(false),
		field.Uint32("sort").Default(0),
		field.Uint64("revision").Default(1),
	}
}
func (Area) Indexes() []ent.Index { return []ent.Index{index.Fields("name")} }
