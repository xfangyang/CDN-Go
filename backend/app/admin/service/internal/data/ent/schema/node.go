package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Node persists M3-01 node inventory. / 节点控制面业务数据。
type Node struct{ ent.Schema }

func (Node) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node", Checks: map[string]string{"cdn_node_revision_positive": "revision > 0", "cdn_node_bandwidth_nonnegative": "bandwidth_limit_bps >= 0", "cdn_node_traffic_nonnegative": "monthly_traffic_limit_bytes IS NULL OR monthly_traffic_limit_bytes >= 0", "cdn_node_cache_nonnegative": "cache_max_size IS NULL OR cache_max_size >= 0"}}}
}
func (Node) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}} }
func (Node) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").Default("").MaxLen(100),
		field.Uint64("area_id").Positive(),
		field.String("main_ip").NotEmpty().MaxLen(45),
		field.Enum("type").Values("L1", "L2").Optional().Nillable(),
		field.Enum("status").Values("PENDING_INIT", "ENABLED", "DISABLED", "DELETING").Default("PENDING_INIT"),
		field.Uint64("bandwidth_limit_bps").Default(0),
		field.Uint64("monthly_traffic_limit_bytes").Optional().Nillable(),
		field.String("cache_dir").Optional().Nillable(),
		field.Uint64("cache_max_size").Optional().Nillable(),
		field.String("log_dir").Optional().Nillable(),
		field.Uint32("sort").Default(0),
		field.String("remark").Default(""),
		field.JSON("labels", []string{}).Default([]string{}).Annotations(entsql.Default("[]")),
		field.Uint64("revision").Default(1),
		field.Uint64("lifecycle_operation_id").Default(0),
		field.Time("deleted_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
	}
}
func (Node) Indexes() []ent.Index {
	return []ent.Index{index.Fields("area_id"), index.Fields("main_ip"), index.Fields("status", "deleted_at")}
}
