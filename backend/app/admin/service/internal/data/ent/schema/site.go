package schema

import (
	"encoding/json"

	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SiteGroup is a user's own label for organising websites. / §8.7.
type SiteGroup struct{ ent.Schema }

func (SiteGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_site_group"}}
}
func (SiteGroup) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (SiteGroup) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.String("name").NotEmpty().MaxLen(64),
	}
}
func (SiteGroup) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id", "name").Unique()}
}

// Site is one accelerated website. Settings hold the §9.9 tab sections; a new
// site copies the default settings instead of referencing them. / R-SITE-02, §8.7.
type Site struct{ ent.Schema }

func (Site) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_site",
		Checks: map[string]string{
			"cdn_site_revision_positive":   "revision > 0 AND settings_schema_version > 0",
			"cdn_site_deleted_at_disabled": "deleted_at IS NULL OR status = 'DISABLED'",
		},
	}}
}
func (Site) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}} }
func (Site) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.Uint64("user_package_id").Positive(),
		field.Uint64("group_id").Positive().Optional().Nillable(),
		// acl_id is the ACL chosen in 高级设置 → 访问控制; an ACL in use cannot be deleted. / R-ACL-02
		field.Uint64("acl_id").Positive().Optional().Nillable(),
		// The CC rule group the site runs (默认防护) and the one it switches to under load
		// (自动切换); a group in use cannot be deleted. / R-CC-05, M7-05
		field.Uint64("cc_group_id").Positive().Optional().Nillable(),
		field.Uint64("cc_switch_group_id").Positive().Optional().Nillable(),
		// Signs the site's verification cookies on every node; sealed with the master key. / R-CC-03
		field.String("cc_key_ciphertext").Optional().Nillable().Sensitive(),
		field.Enum("status").Values("ENABLED", "DISABLED").Default("ENABLED"),
		field.JSON("disable_reasons", []string{}).Default([]string{}),
		field.Bool("http_enabled").Default(true),
		field.JSON("http_ports", []int{}).Default([]int{80}),
		field.Bool("https_enabled").Default(false),
		field.JSON("https_ports", []int{}).Default([]int{}),
		// Certificates arrive in S6; 0 means none and keeps this table independent.
		field.Uint64("certificate_id").Default(0),
		field.Uint64("l2_config_id").Default(0),
		field.JSON("settings", json.RawMessage{}).Default(json.RawMessage("{}")),
		field.Uint32("settings_schema_version").Default(1),
		field.String("remark").MaxLen(255).Default(""),
		field.Uint64("revision").Positive().Default(1),
		field.Time("deleted_at").SchemaType(packageUsageTimestamp).Optional().Nillable(),
	}
}
func (Site) Edges() []ent.Edge {
	restrict := entsql.OnDelete(entsql.Restrict)
	return []ent.Edge{
		edge.To("user_package", UserPackage.Type).Field("user_package_id").Required().Unique().Annotations(restrict),
		edge.To("group", SiteGroup.Type).Field("group_id").Unique().Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("acl", Acl.Type).Field("acl_id").Unique().Annotations(restrict),
		edge.To("cc_group", CcRuleGroup.Type).Field("cc_group_id").Unique().Annotations(restrict),
		edge.To("cc_switch_group", CcRuleGroup.Type).Field("cc_switch_group_id").Unique().Annotations(restrict),
		edge.To("domains", SiteDomain.Type),
	}
}
func (Site) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "id"),
		index.Fields("user_package_id").Annotations(entsql.IndexWhere("deleted_at IS NULL")),
		index.Fields("group_id"),
		index.Fields("acl_id").Annotations(entsql.IndexWhere("acl_id IS NOT NULL")),
		index.Fields("cc_group_id").Annotations(entsql.IndexWhere("cc_group_id IS NOT NULL")),
		index.Fields("cc_switch_group_id").Annotations(entsql.IndexWhere("cc_switch_group_id IS NOT NULL")),
	}
}

// SiteDomain keeps one row per domain. deleted_at mirrors the owning site so a
// partial unique index enforces global uniqueness among live sites. / R-SITE-01, R-SITE-11.
type SiteDomain struct{ ent.Schema }

func (SiteDomain) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_site_domain"}}
}
func (SiteDomain) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (SiteDomain) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("site_id").Positive().Immutable(),
		field.String("domain").NotEmpty().MaxLen(253).Immutable(),
		field.Bool("is_wildcard").Default(false).Immutable(),
		field.Time("deleted_at").SchemaType(packageUsageTimestamp).Optional().Nillable(),
	}
}
func (SiteDomain) Edges() []ent.Edge {
	return []ent.Edge{edge.From("site", Site.Type).Ref("domains").Field("site_id").Required().Unique().Immutable()}
}
func (SiteDomain) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("domain").Unique().Annotations(entsql.IndexWhere("deleted_at IS NULL")),
		index.Fields("site_id"),
	}
}
