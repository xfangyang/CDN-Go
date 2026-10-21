package schema

import (
	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// NodeAgent persists M3-01 node inventory. / 节点控制面业务数据。
type NodeAgent struct{ ent.Schema }

func (NodeAgent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node_agent"}}
}
func (NodeAgent) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (NodeAgent) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("node_id").Positive().Unique(),
		field.String("installation_id").NotEmpty().Unique(),
		field.String("registration_request_id").NotEmpty().Unique(),
		field.String("credential_hash").NotEmpty().Sensitive(),
		field.String("credential_ciphertext").NotEmpty().Sensitive(),
		field.Time("credential_revoked_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
		field.String("agent_version").Default(""),
		field.String("openresty_version").Default(""),
		field.Strings("capabilities").Optional(),
		field.JSON("supported_schema_versions", []uint32{}).Optional(),
		field.Strings("reported_ips").Optional(),
		field.Uint64("reported_applied_version").Default(0),
		field.JSON("metrics", &agentpb.Metrics{}).Optional(),
		field.String("os").Default(""),
		field.String("arch").Default(""),
		field.Time("last_heartbeat_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
		field.Bool("online").Default(false),
		field.String("es_api_key_id").Optional().Nillable(),
	}
}
