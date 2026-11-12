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

type UserPackage struct{ ent.Schema }

func (UserPackage) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_user_package",
		Checks: map[string]string{
			"cdn_user_package_revision_positive": "revision > 0 AND dns_epoch > 0 AND cname_epoch >= 0 AND cname_epoch <= dns_epoch",
			"cdn_user_package_time_order":        "expires_at > started_at AND cname_delete_after > expires_at",
			"cdn_user_package_used_nonnegative":  "used_bytes >= 0",
			"cdn_user_package_deleted_at_status": "deleted_at IS NULL OR status = 'DELETED'",
		},
	}}
}

func (UserPackage) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (UserPackage) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.Uint64("plan_id").Positive(),
		field.String("name").NotEmpty().MaxLen(128),
		field.JSON("plan_snapshot_json", json.RawMessage{}),
		field.Uint64("line_group_id").Positive(),
		field.Uint64("backup_line_group_id").Positive().Optional().Nillable(),
		field.Uint64("root_domain_id").Positive(),
		field.String("root_domain").NotEmpty().MaxLen(253),
		field.Uint64("dns_account_id").Positive(),
		field.String("cname_label").MinLen(12).MaxLen(12).Unique().Immutable(),
		field.String("cname_fqdn").NotEmpty().MaxLen(253).Unique(),
		field.String("line_fqdn").NotEmpty().MaxLen(253),
		field.Time("started_at").Immutable(),
		field.Time("expires_at"),
		field.Time("cname_delete_after"),
		field.Time("deleted_at").SchemaType(packageUsageTimestamp).Optional().Nillable(),
		field.Enum("status").Values("ACTIVE", "EXPIRED", "DISABLED", "DELETED").Default("ACTIVE"),
		field.JSON("disable_reasons", []string{}).Default([]string{}),
		field.String("admin_stop_note").MaxLen(512).Default(""),
		field.JSON("admin_actions_json", json.RawMessage{}).Default(json.RawMessage("[]")),
		field.Bool("stop_on_exhausted").Default(true),
		field.Int64("used_bytes").NonNegative().Default(0),
		field.Time("current_month_start"),
		field.Time("usage_review_at").SchemaType(packageUsageTimestamp).Optional().Nillable(),
		field.JSON("extra_quota_json", json.RawMessage{}).Default(json.RawMessage("{}")),
		field.Uint64("revision").Positive().Default(1),
		field.Uint64("dns_epoch").Positive().Default(1),
		field.Uint64("cname_epoch").Default(0),
	}
}

func (UserPackage) Edges() []ent.Edge {
	restrict := entsql.OnDelete(entsql.Restrict)
	return []ent.Edge{
		edge.To("plan", PackagePlan.Type).Field("plan_id").Required().Unique().Annotations(restrict),
		edge.To("line_group", LineGroup.Type).Field("line_group_id").Required().Unique().Annotations(restrict),
		edge.To("backup_line_group", LineGroup.Type).Field("backup_line_group_id").Unique().Annotations(restrict),
		edge.To("root", RootDomain.Type).Field("root_domain_id").Required().Unique().Annotations(restrict),
		edge.To("dns_account", DNSAccount.Type).Field("dns_account_id").Required().Unique().Annotations(restrict),
	}
}

func (UserPackage) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "id"),
		index.Fields("status", "expires_at"),
		index.Fields("line_group_id", "root_domain_id"),
		index.Fields("backup_line_group_id", "root_domain_id"),
		index.Fields("root_domain_id"),
		index.Fields("usage_review_at", "id"),
	}
}
