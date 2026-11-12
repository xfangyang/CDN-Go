package schema

import (
	"encoding/json"

	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// UsagePackageMinute stores the current allocation and a replay checkpoint.
// The node's authoritative minute remains in cdn_usage_minute.
type UsagePackageMinute struct{ ent.Schema }

func (UsagePackageMinute) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_usage_package_minute", Checks: map[string]string{
		"cdn_usage_package_minute_identity": "user_package_id > 0",
		"cdn_usage_package_minute_state":    "state IN ('ACCOUNTED', 'OUTSIDE_TERM', 'PENDING')",
		"cdn_usage_package_minute_amounts":  "body_bytes >= 0 AND pool_debit >= 0 AND uncovered_bytes >= 0 AND month_raw_bytes >= 0 AND month_used_bytes >= 0 AND month_pool_bytes >= 0",
	}}}
}

func (UsagePackageMinute) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}} }

func (UsagePackageMinute) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_package_id").Positive().Immutable(),
		field.Time("minute").SchemaType(packageUsageTimestamp).Immutable(),
		field.Enum("state").Values("ACCOUNTED", "OUTSIDE_TERM", "PENDING"),
		field.Int64("body_bytes").NonNegative(),
		field.Int64("pool_debit").NonNegative(),
		field.Int64("uncovered_bytes").NonNegative(),
		field.JSON("pack_debits", json.RawMessage{}),
		field.Int64("month_raw_bytes").NonNegative(),
		field.Int64("month_used_bytes").NonNegative(),
		field.Int64("month_pool_bytes").NonNegative(),
	}
}

func (UsagePackageMinute) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_package_id", "minute").Unique()}
}

type PackageUsageAdjustment struct{ ent.Schema }

func (PackageUsageAdjustment) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_package_usage_adjustment", Checks: map[string]string{
		"cdn_package_usage_adjustment_identity": "user_package_id > 0 AND actor_id > 0",
		"cdn_package_usage_adjustment_amounts":  "previous_bytes >= 0 AND target_bytes >= 0 AND delta_bytes = target_bytes - previous_bytes",
	}}}
}

func (PackageUsageAdjustment) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}} }

func (PackageUsageAdjustment) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_package_id").Positive().Immutable(),
		field.Uint32("actor_id").Positive().Immutable(),
		field.Time("occurred_at").SchemaType(packageUsageTimestamp).Immutable(),
		field.Time("month_start").SchemaType(packageUsageTimestamp).Immutable(),
		field.Int64("previous_bytes").NonNegative().Immutable(),
		field.Int64("target_bytes").NonNegative().Immutable(),
		field.Int64("delta_bytes").Immutable(),
		field.String("reason").NotEmpty().MaxRuneLen(512).Immutable(),
	}
}

func (PackageUsageAdjustment) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_package_id", "occurred_at", "id")}
}

// PackageUsageQuota records the base quota from the sold snapshot at the
// instant it becomes effective. Upgrade grants have their own history.
type PackageUsageQuota struct{ ent.Schema }

func (PackageUsageQuota) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_package_usage_quota", Checks: map[string]string{
		"cdn_package_usage_quota_values": "user_package_id > 0 AND base_bytes >= 0",
	}}}
}

func (PackageUsageQuota) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}} }

func (PackageUsageQuota) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_package_id").Positive().Immutable(),
		field.Time("effective_at").SchemaType(packageUsageTimestamp).Immutable(),
		field.Int64("base_bytes").NonNegative(),
	}
}

func (PackageUsageQuota) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_package_id", "effective_at").Unique()}
}

// PackageUsageDirty coalesces all pending logical minute writes for one
// sold package to the earliest changed minute.
type PackageUsageDirty struct{ ent.Schema }

func (PackageUsageDirty) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_package_usage_dirty", Checks: map[string]string{
		"cdn_package_usage_dirty_values": "user_package_id > 0",
	}}}
}

func (PackageUsageDirty) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("id").StorageKey("user_package_id").Positive().Immutable(),
		field.Time("minute").SchemaType(packageUsageTimestamp),
	}
}

func (PackageUsageDirty) Indexes() []ent.Index {
	return []ent.Index{index.Fields("minute", "id")}
}

var packageUsageTimestamp = map[string]string{dialect.Postgres: "timestamptz"}
