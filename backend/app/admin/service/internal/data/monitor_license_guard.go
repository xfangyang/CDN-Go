package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"context"
	"fmt"
	"slices"
	"strings"
)

type monitorProjectionKey struct{ ID uint64 }

func monitorMutationExempt(ctx context.Context, m ent.Mutation) bool {
	if scope, ok := ctx.Value(monitorProjectionKey{}).(uint64); ok && scope > 0 && m.Type() == "MonitorResult" && m.Op() == ent.OpUpdateOne {
		id, exists := m.(interface{ ID() (uint64, bool) }).ID()
		value, set := m.Field("es_index")
		if !exists || id != scope || !set || !strings.HasPrefix(fmt.Sprint(value), ".ds-cdn-monitor-result-") {
			return false
		}
		return monitorMutationFields(m, []string{"es_index", "updated_at"}, false)
	}
	enabled, _ := ctx.Value(monitorObservationKey{}).(bool)
	if !enabled {
		return false
	}
	switch m.Type() {
	case "MonitorPoint":
		return m.Op() == ent.OpUpdateOne && monitorMutationFields(m, []string{"last_heartbeat_at", "monitor_version", "capabilities", "updated_at"}, false)
	case "MonitorSetting":
		if m.Op() != ent.OpCreate {
			return false
		}
		identity, ok := m.(interface{ ID() (uint64, bool) })
		if !ok {
			return false
		}
		if id, set := identity.ID(); !set || id != 1 {
			return false
		}
		return monitorMutationFields(m, []string{"id", "revision", "configuration_version", "created_at", "updated_at"}, false)
	case "MonitorTarget":
		fields := []string{"id", "node_id", "node_ip_id", "ip", "policy_id", "policy_version", "assignment_version", "revision", "state", "consecutive_failures", "consecutive_successes", "availability_paused", "bandwidth_paused", "bandwidth_revoked", "pending", "dns_status", "last_error", "last_round_id", "judged_at", "qualified_at", "withdrawn", "deleted_at", "created_at", "updated_at"}
		if m.Op() == ent.OpCreate {
			fields = append(fields, "applied_paused")
		}
		return m.Op().Is(ent.OpCreate|ent.OpUpdateOne) && monitorMutationFields(m, fields, true)
	case "MonitorRound":
		return m.Op().Is(ent.OpCreate|ent.OpUpdateOne) && monitorMutationFields(m, []string{"id", "target_id", "target_version", "policy_version", "assignment_version", "slot_start", "deadline", "snapshot_json", "settled_at", "status", "evidence_json", "created_at", "updated_at"}, false)
	case "MonitorResult":
		return m.Op() == ent.OpCreate && monitorMutationFields(m, []string{"id", "round_id", "target_id", "point_id", "sha256", "result_json", "received_at", "receipt", "es_index", "created_at", "updated_at"}, false)
	case "MonitorBandwidthState":
		return m.Op().Is(ent.OpCreate|ent.OpUpdateOne) && monitorMutationFields(m, []string{"id", "node_id", "revision", "consecutive_exceeded", "consecutive_recovered", "paused", "state", "boot_id", "sampled_at", "sampled_tx_bps", "sample_digest", "qualified_at", "created_at", "updated_at"}, false)
	case "MonitorSwitchLog":
		return m.Op().Is(ent.OpCreate|ent.OpUpdateOne) && monitorMutationFields(m, []string{"id", "target_id", "node_id", "node_ip_id", "ip", "event", "pause_reasons", "desired_paused", "dns_status", "error_code", "line_group_ids", "dns_task_ids", "configuration_version", "target_revision", "outbox_id", "created_at", "updated_at"}, false)
	case "Outbox", "SystemTask":
		if m.Op() != ent.OpCreate {
			return false
		}
		kind, ok := m.Field("type")
		if !ok || !slices.Contains([]string{biz.MonitorConvergeTask, biz.MonitorNoticeTask, biz.MonitorProjectionTask}, fmt.Sprint(kind)) {
			return false
		}
		key, has := m.Field("event_key")
		if m.Type() == "SystemTask" {
			key, has = m.Field("idempotency_key")
		}
		if !has || !strings.HasPrefix(fmt.Sprint(key), "monitor:") {
			return false
		}
		edges := m.AddedEdges()
		if m.Type() == "SystemTask" && slices.Equal(edges, []string{"outbox"}) {
			edges = nil
		}
		return len(edges)+len(m.RemovedEdges())+len(m.ClearedEdges()) == 0
	case "NotificationTask":
		v, ok := m.Field("event_key")
		kind, kok := m.Field("message_type")
		return m.Op() == ent.OpCreate && ok && kok && strings.HasPrefix(fmt.Sprint(v), "monitor:notice:") && slices.Contains([]string{"MONITOR_FAILED", "MONITOR_RECOVERED", "MONITOR_BANDWIDTH"}, fmt.Sprint(kind))
	}
	return false
}
func monitorMutationFields(m ent.Mutation, allowed []string, clear bool) bool {
	if len(m.AddedEdges())+len(m.RemovedEdges())+len(m.ClearedEdges()) != 0 {
		return false
	}
	for _, f := range m.AddedFields() {
		v, ok := m.AddedField(f)
		if m.Type() != "MonitorTarget" || f != "revision" || !ok || v != uint64(1) {
			return false
		}
	}
	if !clear && len(m.ClearedFields()) != 0 {
		return false
	}
	for _, f := range append(m.Fields(), m.ClearedFields()...) {
		if !slices.Contains(allowed, f) {
			return false
		}
	}
	return true
}
