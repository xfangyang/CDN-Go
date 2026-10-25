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

// RootDomain persists the M4-02 DNS domain. / DNS 可靠写入控制面。
type RootDomain struct{ ent.Schema }

func (RootDomain) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_root_domain", Checks: map[string]string{"cdn_root_domain_revision_positive": "revision > 0", "cdn_root_domain_zone_present": "length(zone_id) > 0"}}}
}
func (RootDomain) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (RootDomain) Fields() []ent.Field {
	return []ent.Field{field.String("domain").NotEmpty().MaxLen(253).Unique(), field.Uint64("dns_account_id").Positive(),
		field.String("zone_id").NotEmpty(), field.Bool("enabled").Default(true), field.String("remark").Default(""), field.Uint64("revision").Default(1)}
}
func (RootDomain) Indexes() []ent.Index { return []ent.Index{index.Fields("dns_account_id")} }

func (RootDomain) Edges() []ent.Edge {
	return []ent.Edge{edge.To("account", DNSAccount.Type).Field("dns_account_id").Unique().Required()}
}
