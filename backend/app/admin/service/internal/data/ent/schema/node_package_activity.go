package schema

import (
	"regexp"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// NodePackageActivity retains one bounded, configuration-bound heartbeat projection per node.
// U-082：每个节点只保留当前配置的活动采样和仍有效的已完成分钟。
type NodePackageActivity struct{ ent.Schema }

func (NodePackageActivity) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node_package_activity", Checks: map[string]string{
		"cdn_node_package_activity_identity": "node_id > 0 AND config_version > 0 AND length(config_sha256) = 64",
	}}}
}

func (NodePackageActivity) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("id").StorageKey("node_id").Positive().Immutable(),
		field.Uint64("config_version").Positive(),
		field.String("config_sha256").MaxLen(64).Match(regexp.MustCompile("^[0-9a-f]{64}$")),
		field.Time("sampled_at").SchemaType(packageUsageTimestamp).Optional().Nillable(),
		field.JSON("connections", map[uint64]uint64{}),
		field.JSON("traffic_minutes", map[uint64]map[int64]uint64{}),
	}
}
