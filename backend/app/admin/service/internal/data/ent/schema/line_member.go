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

type LineMember struct{ ent.Schema }

func (LineMember) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_line_member", Checks: map[string]string{"cdn_line_member_revision_positive": "revision > 0", "cdn_line_member_weight_range": "weight >= 1 AND weight <= 100"}}}
}
func (LineMember) Edges() []ent.Edge {
	return []ent.Edge{edge.To("group", LineGroup.Type).Field("line_group_id").Unique().Required(), edge.To("node", Node.Type).Field("node_id").Unique().Required()}
}
func (LineMember) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (LineMember) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("line_group_id").Positive(),
		field.Uint64("node_id").Positive(),
		// Zero is the primary IP sentinel, avoiding NULL-distinct unique keys. / R-NODE-01。
		field.Uint64("node_ip_id").Default(0),
		field.String("ip_snapshot").NotEmpty().MaxLen(15),
		field.String("dns_line").NotEmpty().MaxLen(64),
		field.Enum("role").Values("PRIMARY", "BACKUP").Default("PRIMARY"),
		field.Bool("backup_default").Default(false),
		field.Uint32("weight").Default(1).Min(1).Max(100),
		field.Bool("enabled").Default(true),
		field.Uint64("revision").Default(1),
	}
}
func (LineMember) Indexes() []ent.Index {
	return []ent.Index{index.Fields("line_group_id", "dns_line", "node_id", "node_ip_id").Unique(), index.Fields("node_id"), index.Fields("node_ip_id")}
}
