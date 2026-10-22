package schema

import (
	"cdn-go/app/admin/service/internal/biz"
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// NodeLifecycleOperation is a durable business checkpoint; outbox alone owns execution leases.
type NodeLifecycleOperation struct{ ent.Schema }

func (NodeLifecycleOperation) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node_lifecycle_operation"}}
}
func (NodeLifecycleOperation) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (NodeLifecycleOperation) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("node_id").Positive(), field.Uint64("source_node_id").Default(0),
		field.Enum("action").Values("INITIALIZE", "ENABLE", "DISABLE", "DELETE", "REPLACE"),
		field.String("stage").NotEmpty(), field.Enum("status").Values("PENDING", "WAITING", "DONE").Default("PENDING"),
		field.Uint64("revision").Default(1), field.Uint64("request_revision").Positive(), field.Uint64("source_revision").Default(0),
		field.Uint64("area_id").Default(0), field.String("node_type").Default(""),
		field.JSON("ip_mappings", []biz.NodeIPMapping{}).Optional(),
		field.JSON("member_snapshot", []biz.NodeLifecycleMember{}).Sensitive().Optional(),
		field.Uint64("config_generation").Default(0), field.Uint64("config_version").Default(0), field.Uint64("task_id").Default(0),
		field.String("last_error").Default(""), field.Time("completed_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
	}
}
func (NodeLifecycleOperation) Indexes() []ent.Index {
	return []ent.Index{index.Fields("node_id", "id"), index.Fields("source_node_id", "status")}
}
