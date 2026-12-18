package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ActiveBan is one ban a node carried out, as the Agent reported it. A ban stays here after it
// ends: the rows that expired or were lifted are the 历史拉黑, kept for a while. Reports of the
// same client on the same site while a ban lasts merge into one row. / §8.10, §9.12, M7-07
type ActiveBan struct{ ent.Schema }

func (ActiveBan) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_active_ban"}}
}
func (ActiveBan) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (ActiveBan) Fields() []ent.Field {
	return []ent.Field{
		field.Enum("scope").Values("SITE", "GLOBAL").Default("SITE").Immutable(),
		// 0 for a ban that belongs to no site.
		field.Uint64("site_id").Default(0).Immutable(),
		// The owner of the site, so the user portal lists only its own bans; 0 without a site.
		field.Uint64("user_id").Default(0).Immutable(),
		// The address the client used, and the address the ban covers (an IPv4 address or the /64 of an IPv6 one).
		field.String("ip").NotEmpty().MaxLen(64),
		field.String("network").NotEmpty().MaxLen(64).Immutable(),
		field.Enum("reason").Values("CC", "WAF", "ACL_MANUAL").Default("CC"),
		field.String("rule_ref").Default("").MaxLen(64),
		field.JSON("node_ids", []uint64{}),
		field.Time("banned_at"),
		field.Time("expires_at"),
		field.Time("unbanned_at").Optional().Nillable(),
	}
}
func (ActiveBan) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "network", "expires_at"),
		index.Fields("user_id", "expires_at"),
		index.Fields("expires_at"),
	}
}

// UnblockTask is one request to lift bans early. It names the clients; each node that carried
// the bans receives a node task (UNBLOCK_IP or UNBLOCK_SITE). / §8.10, M7-07
type UnblockTask struct{ ent.Schema }

func (UnblockTask) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_unblock_task"}}
}
func (UnblockTask) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (UnblockTask) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Default(0).Immutable(),
		field.Uint64("requested_by").Default(0).Immutable(),
		field.Enum("kind").Values("IP", "SITE").Immutable(),
		field.Uint64("site_id").Positive().Immutable(),
		field.JSON("ips", []string{}).Immutable(),
		field.JSON("node_task_ids", []uint64{}),
	}
}
func (UnblockTask) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id", "id")}
}
