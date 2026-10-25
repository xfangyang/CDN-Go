package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// DNSAccount persists the M4-02 DNS domain. / DNS 可靠写入控制面。
type DNSAccount struct{ ent.Schema }

func (DNSAccount) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_dns_account", Checks: map[string]string{"cdn_dns_account_revision_positive": "revision > 0 AND credential_revision > 0", "cdn_dns_account_ttl_valid": "ttl > 0 AND ttl <= 4294967295"}}}
}
func (DNSAccount) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (DNSAccount) Fields() []ent.Field {
	return []ent.Field{field.String("name").NotEmpty().MaxLen(100), field.String("provider").NotEmpty().MaxLen(40),
		field.String("credentials_ciphertext").Sensitive(), field.Uint32("ttl").Positive(), field.Bool("enabled").Default(true),
		field.String("remark").Default(""), field.Uint64("revision").Default(1), field.Uint64("credential_revision").Default(1)}
}
func (DNSAccount) Indexes() []ent.Index { return []ent.Index{index.Fields("name")} }
