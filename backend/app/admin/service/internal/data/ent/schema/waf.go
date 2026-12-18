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

// WafLibrary is a named list of WAF rules. A NULL user_id marks a global library every user may
// select; only global libraries can subscribe to an address. / §8.10, §9.14, R-WAF-01
type WafLibrary struct{ ent.Schema }

func (WafLibrary) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_waf_library"}}
}
func (WafLibrary) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (WafLibrary) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Optional().Nillable().Immutable(),
		field.String("name").NotEmpty().MaxLen(64),
		field.String("remark").MaxLen(255).Default(""),
		field.Enum("scope").Values(biz.WAFScopeGlobal, biz.WAFScopeUser).Immutable(),
		field.String("subscription_url").MaxLen(2048).Default(""),
		field.Uint32("subscription_interval_minutes").Default(biz.WAFSubscriptionDefaultEvery),
		field.Time("last_synced_at").Optional().Nillable(),
		field.String("last_sync_error").MaxLen(512).Default(""),
		// next_sync_at is when the subscription is due; the sweep claims a row by moving it forward.
		field.Time("next_sync_at").Optional().Nillable(),
		field.String("builtin_code").MaxLen(32).Default(""),
		field.Uint64("revision").Positive().Default(1),
	}
}
func (WafLibrary) Edges() []ent.Edge {
	return []ent.Edge{edge.From("rules", WafRule.Type).Ref("library")}
}
func (WafLibrary) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "name").Unique().Annotations(entsql.IndexWhere("user_id IS NOT NULL")),
		index.Fields("name").Unique().Annotations(entsql.IndexWhere("user_id IS NULL")),
		index.Fields("builtin_code").Unique().Annotations(entsql.IndexWhere("builtin_code <> ''")),
		index.Fields("next_sync_at").Annotations(entsql.IndexWhere("subscription_url <> ''")),
	}
}

// WafRule is one rule of a library, matched in sort order. external_id is the rule's own id (the
// subscription's, or m1, m2, … on a manual rule). / §8.10
type WafRule struct{ ent.Schema }

func (WafRule) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_waf_rule"}}
}
func (WafRule) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (WafRule) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("library_id").Positive(),
		field.String("external_id").NotEmpty().MaxLen(64),
		field.String("name").NotEmpty().MaxLen(255),
		field.Bool("enabled").Default(true),
		field.Enum("action").Values(biz.WAFActionPass, biz.WAFActionObserve, biz.WAFActionProtect),
		field.JSON("action_config", biz.WAFActionConfig{}).Default(biz.WAFActionConfig{}),
		field.JSON("matcher_groups", []biz.WAFGroup{}).Default([]biz.WAFGroup{}),
		field.Int("sort").Default(0),
		field.Enum("source").Values(biz.WAFSourceManual, biz.WAFSourceSubscription).Default(biz.WAFSourceManual),
	}
}
func (WafRule) Edges() []ent.Edge {
	return []ent.Edge{edge.To("library", WafLibrary.Type).Field("library_id").Required().Unique().Annotations(entsql.OnDelete(entsql.Cascade))}
}
func (WafRule) Indexes() []ent.Index {
	return []ent.Index{index.Fields("library_id", "sort"), index.Fields("library_id", "external_id").Unique()}
}

// SiteWafLibrary is one rule library a site selects; sort is the order the node runs them in.
// A library in use cannot be deleted (RESTRICT); a deleted site's rows go with the site's own
// cleanup. / §9.14, R-WAF-01
type SiteWafLibrary struct{ ent.Schema }

func (SiteWafLibrary) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_site_waf_library"}}
}
func (SiteWafLibrary) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (SiteWafLibrary) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("site_id").Positive(),
		field.Uint64("library_id").Positive(),
		field.Int("sort").Default(0),
	}
}
func (SiteWafLibrary) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("site", Site.Type).Field("site_id").Required().Unique().Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("library", WafLibrary.Type).Field("library_id").Required().Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
func (SiteWafLibrary) Indexes() []ent.Index {
	return []ent.Index{index.Fields("site_id", "library_id").Unique(), index.Fields("library_id")}
}
