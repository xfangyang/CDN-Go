package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"cdn-go/pkg/nodeartifacts"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// InstallToken persists M3-01 node inventory. / 节点控制面业务数据。
type InstallToken struct{ ent.Schema }

func (InstallToken) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_install_token", Checks: map[string]string{"cdn_install_token_expiry_valid": "expires_at > created_at", "cdn_install_token_consumption_pair": "((consumed_at IS NULL AND consumed_node_id IS NULL) OR (consumed_at IS NOT NULL AND consumed_node_id IS NOT NULL))"}}}
}
func (InstallToken) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (InstallToken) Fields() []ent.Field {
	return []ent.Field{
		field.String("token_hash").NotEmpty().Unique().Sensitive(),
		field.Uint64("area_id").Positive(),
		field.String("release_version").NotEmpty(),
		field.String("manifest_sha256").NotEmpty(),
		field.JSON("files", []nodeartifacts.Artifact{}).Immutable(),
		field.Time("expires_at").SchemaType(map[string]string{"postgres": "timestamptz"}),
		field.Time("consumed_at").Optional().Nillable().SchemaType(map[string]string{"postgres": "timestamptz"}),
		field.Uint64("consumed_node_id").Optional().Nillable(),
		field.Uint64("created_by").Positive(),
	}
}
func (InstallToken) Indexes() []ent.Index {
	return []ent.Index{index.Fields("area_id"), index.Fields("release_version")}
}
