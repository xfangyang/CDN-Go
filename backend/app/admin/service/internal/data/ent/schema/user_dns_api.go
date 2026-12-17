package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// UserDNSAPI is a customer's own DNS credentials for certificate DNS-01.
// Credentials are sealed and never read back. / §8.4, §9.10
type UserDNSAPI struct{ ent.Schema }

func (UserDNSAPI) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table:  "cdn_user_dns_api",
		Checks: map[string]string{"cdn_user_dns_api_revision_positive": "revision > 0"},
	}}
}
func (UserDNSAPI) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (UserDNSAPI) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.String("name").NotEmpty().MaxLen(100),
		field.String("provider").NotEmpty().MaxLen(40),
		field.String("credentials_ciphertext").Sensitive(),
		field.Uint64("revision").Positive().Default(1),
	}
}
func (UserDNSAPI) Indexes() []ent.Index { return []ent.Index{index.Fields("user_id", "id")} }
