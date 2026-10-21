package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/routepolicy"
	"context"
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
