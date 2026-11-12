package schema

import (
	"encoding/json"

	business "cdn-go/pkg/entgo/mixin"
	"cdn-go/pkg/money"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PackageChange records the financial result and the old and new delivery
// targets as one immutable change. R-PKG-16, R-PKG-19, R-PKG-20.
type PackageChange struct{ ent.Schema }

func (PackageChange) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_package_change", Checks: map[string]string{
		"cdn_package_change_identity": "user_id > 0 AND operator_id > 0 AND from_plan_id > 0 AND to_plan_id > 0 AND from_plan_id <> to_plan_id",
		"cdn_package_change_amounts":  "remaining_value >= 0 AND remaining_value <> 'NaN' AND new_cost >= 0 AND new_cost <> 'NaN' AND charged_amount >= 0 AND charged_amount <> 'NaN' AND refunded_amount >= 0 AND refunded_amount <> 'NaN' AND (charged_amount = 0 OR refunded_amount = 0) AND (NOT waived OR charged_amount = 0)",
		"cdn_package_change_targets":  "line_changed = (old_line_group_id <> new_line_group_id OR old_backup_line_group_id IS DISTINCT FROM new_backup_line_group_id) AND (mode = 'PRIMARY') = (old_line_group_id <> new_line_group_id) AND (mode = 'BACKUP') = (old_line_group_id = new_line_group_id AND new_backup_line_group_id IS NOT NULL AND new_backup_line_group_id IS DISTINCT FROM old_backup_line_group_id)",
		"cdn_package_change_mode":     "mode IN ('NONE', 'PRIMARY', 'BACKUP') AND (mode <> 'NONE' OR status = 'COMPLETED')",
		"cdn_package_change_status":   "status IN ('PUBLISHING', 'SWITCHING_DNS', 'DRAINING', 'COMPLETED', 'FAILED', 'CANCELLED')",
		"cdn_package_change_cleanup":  "NOT cleanup_pending OR status = 'CANCELLED'",
	}}}
}

func (PackageChange) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (PackageChange) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_package_id").Positive().Immutable(),
		field.Uint64("user_id").Positive().Immutable(),
		field.Uint32("operator_id").Positive().Immutable(),
		field.Uint64("order_id").Positive().Immutable(),
		field.Uint64("from_plan_id").Positive().Immutable(),
		field.Uint64("to_plan_id").Positive().Immutable(),
		field.Uint64("old_line_group_id").Positive().Immutable(),
		field.Uint64("new_line_group_id").Positive().Immutable(),
		field.Uint64("old_backup_line_group_id").Positive().Optional().Nillable().Immutable(),
		field.Uint64("new_backup_line_group_id").Positive().Optional().Nillable().Immutable(),
		field.String("old_line_fqdn").NotEmpty().MaxLen(253).Immutable(),
		field.String("new_line_fqdn").NotEmpty().MaxLen(253).Immutable(),
		field.Enum("mode").Values("NONE", "PRIMARY", "BACKUP").Immutable(),
		field.Enum("status").Values("PUBLISHING", "SWITCHING_DNS", "DRAINING", "COMPLETED", "FAILED", "CANCELLED"),
		packageChangeAmount("remaining_value"),
		packageChangeAmount("new_cost"),
		packageChangeAmount("charged_amount"),
		packageChangeAmount("refunded_amount"),
		field.Bool("waived").Immutable(),
		field.Bool("line_changed").Immutable(),
		field.JSON("quote_json", json.RawMessage{}).Immutable(),
		field.String("last_error").Default(""),
		field.Uint64("switch_generation").Default(0),
		field.Uint64("switch_job_id").Default(0),
		field.Time("switch_paused_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.JSON("switch_state_json", json.RawMessage{}).Default(json.RawMessage("{}")).Annotations(entsql.Default("{}")),
		field.Bool("cleanup_pending").Default(false),
	}
}

func packageChangeAmount(name string) ent.Field {
	return field.Other(name, money.Amount{}).
		SchemaType(map[string]string{dialect.Postgres: money.SQLType, dialect.SQLite: "text"}).
		Immutable()
}

func (PackageChange) Edges() []ent.Edge {
	restrict := entsql.OnDelete(entsql.Restrict)
	return []ent.Edge{
		edge.To("user_package", UserPackage.Type).Field("user_package_id").Required().Unique().Immutable().Annotations(restrict),
		edge.To("order", Order.Type).Field("order_id").Required().Unique().Immutable().Annotations(restrict),
	}
}

func (PackageChange) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("order_id").Unique(),
		index.Fields("user_package_id", "id"),
		index.Fields("user_package_id").Unique().StorageKey("cdn_package_change_one_live").
			Annotations(entsql.IndexWhere("status <> 'COMPLETED'")),
	}
}
