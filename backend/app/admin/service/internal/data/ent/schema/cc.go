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

// CcMatcher is a named "且" list of request conditions. A NULL user_id marks a
// system matcher every user may reference. / §8.10, §9.12, R-CC-01
type CcMatcher struct{ ent.Schema }

func (CcMatcher) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_cc_matcher"}}
}
func (CcMatcher) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (CcMatcher) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Optional().Nillable().Immutable(),
		field.String("name").NotEmpty().MaxLen(64),
		field.JSON("conditions", []biz.CCCondition{}).Default([]biz.CCCondition{}),
		field.Bool("enabled").Default(true),
		field.String("remark").MaxLen(255).Default(""),
	}
}
func (CcMatcher) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "name").Unique().Annotations(entsql.IndexWhere("user_id IS NOT NULL")),
		index.Fields("name").Unique().Annotations(entsql.IndexWhere("user_id IS NULL")),
	}
}

// CcFilter is one verification or rate check; params depend on the type. / §9.12
type CcFilter struct{ ent.Schema }

func (CcFilter) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_cc_filter"}}
}
func (CcFilter) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (CcFilter) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Optional().Nillable().Immutable(),
		field.String("name").NotEmpty().MaxLen(64),
		field.Enum("type").Values(biz.CCFilterTypes...).Immutable(),
		field.JSON("params", biz.CCFilterParams{}).Default(biz.CCFilterParams{}),
		// URL_AUTH signing secret, sealed with the master key (M7-03). NULL for every other type.
		field.String("secret_ciphertext").Optional().Nillable().Sensitive(),
		field.Bool("enabled").Default(true),
		field.String("remark").MaxLen(255).Default(""),
	}
}
func (CcFilter) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "name").Unique().Annotations(entsql.IndexWhere("user_id IS NOT NULL")),
		index.Fields("name").Unique().Annotations(entsql.IndexWhere("user_id IS NULL")),
	}
}

// CcRuleGroup is an ordered list of rules. builtin_code marks the nine seeded
// system groups, which can be edited but never deleted. / R-CC-05, §9.12
type CcRuleGroup struct{ ent.Schema }

func (CcRuleGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_cc_rule_group", Checks: map[string]string{
		"cdn_cc_rule_group_builtin_system": "builtin_code IS NULL OR user_id IS NULL",
	}}}
}
func (CcRuleGroup) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (CcRuleGroup) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Optional().Nillable().Immutable(),
		field.String("name").NotEmpty().MaxLen(64),
		field.String("builtin_code").MaxLen(32).Optional().Nillable().Immutable(),
		field.Bool("visible").Default(true),
		field.Bool("enabled").Default(true),
		field.Int("sort").Default(0),
		field.String("remark").MaxLen(255).Default(""),
		field.Uint64("revision").Positive().Default(1),
	}
}
func (CcRuleGroup) Edges() []ent.Edge {
	return []ent.Edge{edge.From("rules", CcRule.Type).Ref("group")}
}
func (CcRuleGroup) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "name").Unique().Annotations(entsql.IndexWhere("user_id IS NOT NULL")),
		index.Fields("name").Unique().Annotations(entsql.IndexWhere("user_id IS NULL")),
		index.Fields("builtin_code").Unique().Annotations(entsql.IndexWhere("builtin_code IS NOT NULL")),
	}
}

// CcRule is one step of a group: matcher, filter 1, optional filter 2, then
// the action. Matchers and filters in use cannot be deleted. / R-CC-01, R-CC-05
type CcRule struct{ ent.Schema }

func (CcRule) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_cc_rule", Checks: map[string]string{
		"cdn_cc_rule_filters_differ": "filter2_id IS NULL OR filter2_id <> filter1_id",
	}}}
}
func (CcRule) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (CcRule) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("rule_group_id").Positive(),
		field.Uint64("matcher_id").Positive(),
		field.Uint64("filter1_id").Positive(),
		field.Uint64("filter2_id").Positive().Optional().Nillable(),
		field.Enum("action").Values(biz.CCActionBlock, biz.CCActionLog),
		field.Enum("match_mode").Values(biz.CCModeContinue, biz.CCModeStop).Default(biz.CCModeContinue),
		field.Bool("enabled").Default(true),
		field.Int("sort").Default(0),
	}
}
func (CcRule) Edges() []ent.Edge {
	restrict := entsql.OnDelete(entsql.Restrict)
	return []ent.Edge{
		edge.To("group", CcRuleGroup.Type).Field("rule_group_id").Required().Unique().Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("matcher", CcMatcher.Type).Field("matcher_id").Required().Unique().Annotations(restrict),
		edge.To("filter1", CcFilter.Type).Field("filter1_id").Required().Unique().Annotations(restrict),
		edge.To("filter2", CcFilter.Type).Field("filter2_id").Unique().Annotations(restrict),
	}
}
func (CcRule) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("rule_group_id", "sort"),
		index.Fields("matcher_id"),
		index.Fields("filter1_id"),
		index.Fields("filter2_id"),
	}
}
