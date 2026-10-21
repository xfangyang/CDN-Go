package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// NodeIP persists M3-01 node inventory. / 节点控制面业务数据。
type NodeIP struct{ ent.Schema }

func (NodeIP) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node_ip", Checks: map[string]string{"cdn_node_ip_revision_positive": "revision > 0"}}}
}
func (NodeIP) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}} }
func (NodeIP) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("node_id").Positive(),
		field.String("ip").NotEmpty().MaxLen(15),
		field.Bool("enabled").Default(true),
		field.Uint32("sort").Default(0),
		field.String("remark").Default(""),
		field.Uint64("revision").Default(1),
	}
}
func (NodeIP) Indexes() []ent.Index { return []ent.Index{index.Fields("node_id", "ip").Unique()} }
