package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// CacheTask is one purge or preload submission. Per-node progress is derived
// from the node tasks recorded in CacheTaskNode. / §8.9
type CacheTask struct{ ent.Schema }

func (CacheTask) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_cache_task"}}
}
func (CacheTask) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (CacheTask) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.Enum("type").Values("PURGE_URL", "PURGE_DIR", "PRELOAD_URL").Immutable(),
		field.JSON("targets", []string{}).Immutable(),
		field.Uint32("node_total").Default(0),
	}
}
func (CacheTask) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id", "id")}
}

// CacheTaskNode links a cache task to the node task carrying it to one node.
type CacheTaskNode struct{ ent.Schema }

func (CacheTaskNode) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_cache_task_node"}}
}
func (CacheTaskNode) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}} }
func (CacheTaskNode) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("cache_task_id").Positive().Immutable(),
		field.Uint64("node_id").Positive().Immutable(),
		field.Uint64("node_task_id").Positive().Immutable(),
	}
}
func (CacheTaskNode) Indexes() []ent.Index {
	return []ent.Index{index.Fields("cache_task_id", "node_id").Unique()}
}

// CacheQuotaUsage counts a user's daily purge/preload targets. / R-CACHE-02
type CacheQuotaUsage struct{ ent.Schema }

func (CacheQuotaUsage) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_cache_quota_usage", Checks: map[string]string{"cdn_cache_quota_usage_count": "count >= 0"}}}
}
func (CacheQuotaUsage) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}} }
func (CacheQuotaUsage) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive(),
		field.String("date").NotEmpty().MaxLen(10),
		field.Enum("type").Values("PURGE_URL", "PURGE_DIR", "PRELOAD_URL"),
		field.Int64("count").Default(0),
	}
}
func (CacheQuotaUsage) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id", "date", "type").Unique()}
}
