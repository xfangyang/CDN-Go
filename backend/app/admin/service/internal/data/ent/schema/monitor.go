package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"encoding/json"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Monitor resources use the same inventory transaction and license guard as nodes.
type MonitorPoint struct{ ent.Schema }

func (MonitorPoint) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_point"}}
}
func (MonitorPoint) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorPoint) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty().MaxLen(128), field.String("region_label").Default(""), field.Bool("enabled"), field.Uint64("revision").Default(1),
		field.Uint32("heartbeat_interval_seconds").Positive(), field.Uint32("poll_interval_seconds").Positive(), field.Uint32("request_timeout_ms").Positive(), field.Uint32("concurrency").Positive(),
		field.String("installation_id").Optional().Nillable().Unique(), field.String("registration_request_id").Optional().Nillable().Unique(), field.String("credential_hash").Optional().Nillable(), field.Text("credential_ciphertext").Optional().Nillable(),
		field.String("monitor_version").Default(""), field.String("hostname").Default(""), field.String("os").Default(""), field.String("arch").Default(""), field.JSON("capabilities", []string{}).Optional(), field.Time("last_heartbeat_at").Optional().Nillable(), field.Time("deleted_at").Optional().Nillable(),
	}
}

type MonitorPointGroup struct{ ent.Schema }

func (MonitorPointGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_point_group"}}
}
func (MonitorPointGroup) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorPointGroup) Fields() []ent.Field {
	return []ent.Field{field.Uint64("point_id").Positive(), field.Uint64("group_id").Positive()}
}
func (MonitorPointGroup) Indexes() []ent.Index {
	return []ent.Index{index.Fields("point_id", "group_id").Unique(), index.Fields("group_id")}
}

type MonitorInstallToken struct{ ent.Schema }

func (MonitorInstallToken) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_install_token"}}
}
func (MonitorInstallToken) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorInstallToken) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("point_id").Positive(), field.String("token_hash").NotEmpty().Unique(), field.Time("expires_at"), field.Time("consumed_at").Optional().Nillable(), field.JSON("binding_json", json.RawMessage{}),
	}
}

type MonitorGroup struct{ ent.Schema }

func (MonitorGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_group"}}
}
func (MonitorGroup) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorGroup) Fields() []ent.Field {
	return []ent.Field{field.String("name").NotEmpty().MaxLen(128), field.Uint32("minimum_valid_points").Positive(), field.Float("failure_ratio").Min(0).Max(1), field.Uint64("revision").Default(1)}
}

type MonitorPolicy struct{ ent.Schema }

func (MonitorPolicy) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_policy"}}
}
func (MonitorPolicy) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorPolicy) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty().MaxLen(128), field.String("scope").NotEmpty(), field.Uint64("area_id").Default(0), field.Uint64("node_id").Default(0), field.Uint64("node_ip_id").Default(0), field.Bool("enabled"), field.Uint64("revision").Default(1),
		field.String("protocol").NotEmpty(), field.Uint32("port"), field.String("path"), field.String("host"), field.Uint32("expected_status"), field.Uint32("timeout_ms").Positive(), field.Uint32("interval_seconds").Positive(), field.Uint32("consecutive_threshold").Positive(), field.String("action").NotEmpty(), field.JSON("group_ids", []uint64{}), field.Time("deleted_at").Optional().Nillable(),
	}
}
func (MonitorPolicy) Indexes() []ent.Index {
	return []ent.Index{index.Fields("scope", "area_id", "node_id", "node_ip_id"), index.Fields("node_id")}
}

type MonitorSetting struct{ ent.Schema }

func (MonitorSetting) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_setting"}}
}
func (MonitorSetting) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorSetting) Fields() []ent.Field {
	return []ent.Field{
		field.Bool("dns_auto_switch_enabled").Optional().Nillable(), field.Uint64("revision").Default(1), field.Uint64("configuration_version").Default(1), field.Time("enabled_at").Optional().Nillable(), field.JSON("notifications_json", json.RawMessage{}).Optional(),
	}
}

type MonitorTarget struct{ ent.Schema }

func (MonitorTarget) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_target"}}
}
func (MonitorTarget) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorTarget) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("node_id").Positive(), field.Uint64("node_ip_id").Default(0), field.String("ip").NotEmpty(), field.Uint64("policy_id").Default(0), field.Uint64("policy_version").Default(0), field.Uint64("assignment_version").Default(0), field.Uint64("revision").Default(1),
		field.String("state").Default("WAITING"), field.Uint32("consecutive_failures").Default(0), field.Uint32("consecutive_successes").Default(0), field.Bool("availability_paused").Default(false), field.Bool("bandwidth_paused").Default(false), field.Bool("applied_paused").Default(false), field.Bool("pending").Default(false),
		field.String("dns_status").Default("WAITING"), field.String("last_error").Default(""), field.Uint64("last_round_id").Default(0), field.Time("judged_at").Optional().Nillable(), field.Time("qualified_at").Optional().Nillable(), field.Bool("withdrawn").Default(false), field.Bool("bandwidth_revoked").Default(false), field.Time("deleted_at").Optional().Nillable(),
	}
}
func (MonitorTarget) Indexes() []ent.Index {
	return []ent.Index{index.Fields("node_id", "node_ip_id").Unique(), index.Fields("policy_id")}
}

type MonitorRound struct{ ent.Schema }

func (MonitorRound) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_round"}}
}
func (MonitorRound) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorRound) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("target_id").Positive(), field.Uint64("target_version").Positive(), field.Uint64("policy_version").Positive(), field.Uint64("assignment_version").Positive(), field.Time("slot_start"), field.Time("deadline"), field.JSON("snapshot_json", json.RawMessage{}), field.Time("settled_at").Optional().Nillable(), field.String("status").Default("OPEN"), field.JSON("evidence_json", json.RawMessage{}).Optional(),
	}
}
func (MonitorRound) Indexes() []ent.Index {
	return []ent.Index{index.Fields("target_id", "assignment_version", "slot_start").Unique(), index.Fields("deadline", "status")}
}

type MonitorResult struct{ ent.Schema }

func (MonitorResult) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_result"}}
}
func (MonitorResult) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorResult) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("round_id").Positive(), field.Uint64("target_id").Positive(), field.Uint64("point_id").Positive(), field.String("sha256").NotEmpty(), field.JSON("result_json", json.RawMessage{}), field.Time("received_at"), field.String("receipt").NotEmpty(), field.String("es_index").Default(""),
	}
}
func (MonitorResult) Indexes() []ent.Index {
	return []ent.Index{index.Fields("round_id", "point_id").Unique(), index.Fields("target_id")}
}

type MonitorBandwidthState struct{ ent.Schema }

func (MonitorBandwidthState) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_bandwidth"}}
}
func (MonitorBandwidthState) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorBandwidthState) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("node_id").Positive().Unique(), field.Uint32("consecutive_threshold").Optional().Nillable(), field.Uint64("revision").Default(1), field.Uint32("consecutive_exceeded").Default(0), field.Uint32("consecutive_recovered").Default(0), field.Bool("paused").Default(false), field.String("state").Default("UNCONFIGURED"), field.String("boot_id").Default(""), field.Time("sampled_at").Optional().Nillable(), field.Float("sampled_tx_bps").Optional().Nillable(), field.String("sample_digest").Default(""), field.Time("qualified_at").Optional().Nillable(),
	}
}

type MonitorSwitchLog struct{ ent.Schema }

func (MonitorSwitchLog) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_switch_log"}}
}
func (MonitorSwitchLog) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorSwitchLog) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("target_id").Positive(), field.Uint64("node_id").Positive(), field.Uint64("node_ip_id").Default(0), field.String("ip").NotEmpty(), field.String("event").NotEmpty(), field.JSON("pause_reasons", []string{}), field.Bool("desired_paused"), field.String("dns_status").Default("PENDING"), field.String("error_code").Default(""), field.JSON("line_group_ids", []uint64{}).Optional(), field.JSON("dns_task_ids", []uint64{}).Optional(), field.Uint64("configuration_version").Positive(), field.Uint64("target_revision").Positive(), field.Uint64("outbox_id").Optional().Nillable(),
	}
}
func (MonitorSwitchLog) Indexes() []ent.Index {
	return []ent.Index{index.Fields("target_id"), index.Fields("outbox_id")}
}

type MonitorDNSFence struct{ ent.Schema }

func (MonitorDNSFence) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_monitor_dns_fence"}}
}
func (MonitorDNSFence) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (MonitorDNSFence) Fields() []ent.Field {
	return []ent.Field{field.Uint64("outbox_id").Positive().Unique(), field.Uint64("configuration_version").Positive(), field.Uint64("gate_revision").Positive(), field.JSON("targets_json", json.RawMessage{})}
}
