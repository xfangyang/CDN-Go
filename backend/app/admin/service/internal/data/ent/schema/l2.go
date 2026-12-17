package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// L2 resources share the inventory transaction and never cascade deletion. / U-065。
type L2Config struct{ ent.Schema }

func (L2Config) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_l2_config", Checks: map[string]string{"cdn_l2_config_revision_positive": "revision > 0"}}}
}
func (L2Config) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (L2Config) Fields() []ent.Field {
	return []ent.Field{field.String("name").NotEmpty().MaxLen(128), field.Uint64("area_id").Positive(), field.Enum("mode").Values("CACHE_ONLY", "GLOBAL"), field.Enum("load_method").Values("ROUND_ROBIN", "URL_HASH"), field.Uint64("revision").Default(1)}
}
func (L2Config) Edges() []ent.Edge {
	return []ent.Edge{edge.To("area", Area.Type).Field("area_id").Unique().Required()}
}
func (L2Config) Indexes() []ent.Index { return []ent.Index{index.Fields("area_id")} }

type L2Member struct{ ent.Schema }

func (L2Member) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_l2_member", Checks: map[string]string{"cdn_l2_member_revision_positive": "revision > 0", "cdn_l2_member_weight_range": "weight >= 1 AND weight <= 100"}}}
}
func (L2Member) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (L2Member) Fields() []ent.Field {
	return []ent.Field{field.Uint64("l2_config_id").Positive(), field.Uint64("node_id").Positive(), field.Uint32("weight").Default(1).Min(1).Max(100), field.Uint64("condition_id").Default(0), field.Uint64("revision").Default(1)}
}
func (L2Member) Edges() []ent.Edge {
	return []ent.Edge{edge.To("config", L2Config.Type).Field("l2_config_id").Unique().Required(), edge.To("node", Node.Type).Field("node_id").Unique().Required()}
}
func (L2Member) Indexes() []ent.Index {
	return []ent.Index{index.Fields("l2_config_id", "node_id", "condition_id").Unique(), index.Fields("node_id"), index.Fields("condition_id")}
}

type L2Condition struct{ ent.Schema }

func (L2Condition) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_l2_condition", Checks: map[string]string{"cdn_l2_condition_revision_positive": "revision > 0"}}}
}
func (L2Condition) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (L2Condition) Fields() []ent.Field {
	return []ent.Field{field.String("name").NotEmpty().MaxLen(128), field.Bool("builtin").Default(false), field.String("builtin_key").Optional().Nillable().Unique().Immutable(), field.Text("expression_json").NotEmpty(), field.Uint64("revision").Default(1)}
}
