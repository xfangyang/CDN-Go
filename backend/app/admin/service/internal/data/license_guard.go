package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/routepolicy"
	"context"
	"fmt"
	"slices"
)

// InstallWriteGuard protects retained GoWind and new repositories, including direct calls. / R-LIC-05：数据写入兜底不依赖 HTTP。
func (r *LicenseRuntimeRepo) InstallWriteGuard() {
	r.client.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if licenseMutationExempt(ctx, m) {
				return next.Mutate(ctx, m)
			}
			c := m.(interface{ Client() *ent.Client }).Client()
			if err := r.CheckWriteClient(ctx, c); err != nil {
				return nil, err
			}
			return next.Mutate(ctx, m)
		})
	})
}
func licenseMutationExempt(ctx context.Context, m ent.Mutation) bool {
	if monitorMutationExempt(ctx, m) {
		return true
	}
	if telemetryFailureAlertExempt(ctx, m) {
		return true
	}
	if biz.AgentIngest(ctx) && telemetryMutationExempt(m) {
		return true
	}
	if biz.AgentIngest(ctx) && m.Type() == "NodeAgent" && m.Op().Is(ent.OpUpdate|ent.OpUpdateOne) {
		allowed := []string{"last_heartbeat_at", "online", "agent_version", "openresty_version", "capabilities", "supported_schema_versions", "reported_applied_version", "metrics", "updated_at"}
		for _, f := range append(append(m.Fields(), m.ClearedFields()...), m.AddedFields()...) {
			if !slices.Contains(allowed, f) {
				return false
			}
		}
		return len(m.AddedEdges()) == 0 && len(m.RemovedEdges()) == 0 && len(m.ClearedEdges()) == 0
	}
	if biz.AgentIngest(ctx) && m.Op().Is(ent.OpUpdate|ent.OpUpdateOne) {
		var allowed []string
		switch m.Type() {
		case "ConfigState":
			allowed = []string{"status", "applied_version", "last_error", "updated_at"}
		case "NodeConfigVersion":
			allowed = []string{"status", "rollback_version", "error_code", "result_hash", "result_ciphertext", "updated_at"}
		}
		if allowed != nil {
			for _, f := range append(append(m.Fields(), m.ClearedFields()...), m.AddedFields()...) {
				if !slices.Contains(allowed, f) {
					return false
				}
			}
			return len(m.AddedEdges()) == 0 && len(m.RemovedEdges()) == 0 && len(m.ClearedEdges()) == 0
		}
	}
	// These private persistence types have no generic HTTP CRUD registration.
	if m.Type() == "LicenseRuntime" || m.Type() == "LicenseEvent" {
		return true
	}
	a := biz.LicenseAction(ctx)
	audit := slices.Contains([]string{"ApiAuditLog", "LoginAuditLog", "OperationAuditLog", "PermissionAuditLog", "DataAccessAuditLog", "PolicyEvaluationLog"}, m.Type())
	if audit && (m.Op().Is(ent.OpCreate) || a == routepolicy.LicenseMaintenance) {
		return true
	}
	if biz.TaskLifecycle(ctx) && m.Op().Is(ent.OpUpdate|ent.OpUpdateOne) {
		// The only DNSRecordState lifecycle write is a complete, proven
		// zero-effect intent reset. It cannot acknowledge or alter a DNS object.
		if m.Type() == "DNSRecordState" && m.Op() == ent.OpUpdateOne {
			generation, gok := m.Field("intent_generation")
			operation, ook := m.Field("intent_operation")
			if !gok || generation != uint64(0) || !ook || operation != "" {
				return false
			}
			if !slices.Equal(m.ClearedFields(), []string{"intent_json"}) || len(m.AddedFields())+len(m.AddedEdges())+len(m.RemovedEdges())+len(m.ClearedEdges()) != 0 {
				return false
			}
			for _, f := range m.Fields() {
				if !slices.Contains([]string{"intent_generation", "intent_operation", "updated_at"}, f) {
					return false
				}
			}
			return true
		}
		// M4-04: persisting a proven zero-effect receipt cannot authorize a DNS
		// operation, change an approval or clear an uncertain external effect.
		if m.Type() == "DNSReconcileAction" && m.Op() == ent.OpUpdateOne {
			value, ok := m.Field("intent_started")
			if !ok || value != false {
				return false
			}
			if len(m.ClearedFields())+len(m.AddedFields())+len(m.AddedEdges())+len(m.RemovedEdges())+len(m.ClearedEdges()) != 0 {
				return false
			}
			for _, f := range m.Fields() {
				if f != "intent_started" && f != "updated_at" {
					return false
				}
			}
			return true
		}
		var allowed []string
		switch m.Type() {
		case "Outbox":
			allowed = []string{"status", "attempts", "next_attempt_at", "last_error", "lease_until", "revision", "completed_at", "first_failed_at", "payload_ciphertext", "updated_at"}
		case "SystemTask":
			allowed = []string{"started_at", "cancel_requested_at", "failures", "alert_sent", "updated_at", "license_wait_started_at", "license_wait_nanoseconds"}
		case "NodeTask":
			allowed = []string{"result_ciphertext", "result_hash", "result_revision", "updated_at"}
		case "NotificationTask":
			allowed = []string{"updated_at"}
		}
		if allowed != nil {
			valid := true
			for _, f := range append(append(m.Fields(), m.ClearedFields()...), m.AddedFields()...) {
				if !slices.Contains(allowed, f) {
					valid = false
				}
			}
			if valid {
				return true
			}
		}
	}
	if a == routepolicy.LicenseMaintenance && m.Type() == "IdempotencyRecord" && m.Op().Is(ent.OpDelete|ent.OpDeleteOne) {
		return true
	}
	if a != routepolicy.LicenseSecurity {
		return false
	}
	switch m.Type() {
	case "AccountSecurity", "UserMfaFactor", "EmailVerification", "UserCredential":
		return true
	case "Outbox", "SystemTask", "NotificationDelivery", "NotificationTask":
		return true // Only fixed, revalidated recovery-mail execution contexts use this scope.
	case "User":
		if !m.Op().Is(ent.OpUpdate|ent.OpUpdateOne) || len(m.AddedEdges()) > 0 || len(m.RemovedEdges()) > 0 || len(m.ClearedEdges()) > 0 {
			return false
		}
		for _, f := range append(m.Fields(), m.ClearedFields()...) {
			if !slices.Contains([]string{"last_login_at", "last_login_ip", "updated_at", "updated_by"}, f) {
				return false
			}
		}
		return true
	}
	return false
}

// Only queueTaskFailureAlert sets this private scope after reading an actual
// failed ES task. It persists the existing alarm intent; delivery keeps the
// normal notification/license policy. No HTTP input can create this scope.
type telemetryFailureAlertKey struct{}

func telemetryFailureAlertExempt(ctx context.Context, m ent.Mutation) bool {
	id, _ := ctx.Value(telemetryFailureAlertKey{}).(uint64)
	if id == 0 {
		return false
	}
	value := func(name string) string {
		v, ok := m.Field(name)
		if !ok {
			return ""
		}
		return fmt.Sprint(v)
	}
	event := fmt.Sprintf("task-failed:%d", id)
	switch m.Type() {
	case "InternalMessage":
		return m.Op().Is(ent.OpCreate) && value("tenant_id") == "0" && value("sender_id") == "0"
	case "Outbox":
		return m.Op().Is(ent.OpCreate) && value("type") == "INTERNAL_FANOUT" && value("event_key") == event
	case "SystemTask":
		if m.Op().Is(ent.OpCreate) {
			return value("type") == "INTERNAL_FANOUT" && value("idempotency_key") == event
		}
		if !m.Op().Is(ent.OpUpdateOne) {
			return false
		}
		for _, f := range append(append(m.Fields(), m.ClearedFields()...), m.AddedFields()...) {
			if !slices.Contains([]string{"failure_alert", "resource_type", "resource_id", "updated_at"}, f) {
				return false
			}
		}
		return value("failure_alert") == "true" && value("resource_type") == "system_task" && value("resource_id") == fmt.Sprint(id)
	case "NotificationTask":
		return m.Op().Is(ent.OpCreate) && value("event_key") == event && value("message_type") == "TASK_FAILED" && value("channel") == "INTERNAL"
	}
	return false
}

// Only the internal ingestion context can create telemetry projections/tasks.
// No inventory, credential, configuration or arbitrary outbox write is exempted.
func telemetryMutationExempt(m ent.Mutation) bool {
	// SystemTask's required outbox_id is represented as its sole added edge.
	edges := m.AddedEdges()
	if m.Type() == "SystemTask" && m.Op().Is(ent.OpCreate) && len(edges) == 1 && edges[0] == "outbox" {
		edges = nil
	}
	if len(edges)+len(m.RemovedEdges())+len(m.ClearedEdges()) != 0 {
		return false
	}
	if m.Type() == "TelemetryDocument" && m.Op().Is(ent.OpCreate|ent.OpUpdate|ent.OpUpdateOne) {
		for _, f := range append(append(m.Fields(), m.ClearedFields()...), m.AddedFields()...) {
			if !slices.Contains([]string{"id", "node_id", "stream", "document", "sha256", "revision", "backing_index"}, f) {
				return false
			}
		}
		return true
	}
	if m.Type() == "NodePackageActivity" && m.Op().Is(ent.OpCreate|ent.OpUpdate|ent.OpUpdateOne) {
		for _, f := range append(append(m.Fields(), m.ClearedFields()...), m.AddedFields()...) {
			if !slices.Contains([]string{"id", "config_version", "config_sha256", "sampled_at", "connections", "traffic_minutes"}, f) {
				return false
			}
		}
		return true
	}
	if !m.Op().Is(ent.OpCreate) || (m.Type() != "Outbox" && m.Type() != "SystemTask") {
		return false
	}
	kind, ok := m.Field("type")
	return ok && kind == biz.TelemetryTask
}
