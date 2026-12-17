package schema

import (
	"cdn-go/app/admin/service/internal/biz"
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Acl is an ordered list of allow or deny rules with a default action. A NULL
// user_id marks a system ACL every user may reference. / §8.10, §9.13, R-ACL-01
type Acl struct{ ent.Schema }

func (Acl) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_acl"}}
}
func (Acl) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (Acl) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Optional().Nillable().Immutable(),
		field.String("name").NotEmpty().MaxLen(64),
		field.Enum("default_action").Values(biz.ACLActionAllow, biz.ACLActionDeny).Default(biz.ACLActionAllow),
		field.Bool("enabled").Default(true),
		field.String("remark").MaxLen(255).Default(""),
		field.Uint64("revision").Positive().Default(1),
	}
}
func (Acl) Edges() []ent.Edge {
	return []ent.Edge{edge.From("rules", AclRule.Type).Ref("acl")}
}
func (Acl) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "name").Unique().Annotations(entsql.IndexWhere("user_id IS NOT NULL")),
		index.Fields("name").Unique().Annotations(entsql.IndexWhere("user_id IS NULL")),
	}
}

// AclRule is one step of an ACL, matched in sort order. / R-ACL-01
type AclRule struct{ ent.Schema }

func (AclRule) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_acl_rule"}}
}
func (AclRule) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (AclRule) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("acl_id").Positive(),
		field.JSON("conditions", []biz.CCCondition{}).Default([]biz.CCCondition{}),
		field.Enum("action").Values(biz.ACLActionAllow, biz.ACLActionDeny),
		field.Int("sort").Default(0),
	}
}
func (AclRule) Edges() []ent.Edge {
	return []ent.Edge{edge.To("acl", Acl.Type).Field("acl_id").Required().Unique().Annotations(entsql.OnDelete(entsql.Cascade))}
}
func (AclRule) Indexes() []ent.Index { return []ent.Index{index.Fields("acl_id", "sort")} }
