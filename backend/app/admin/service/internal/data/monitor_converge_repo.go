package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/monitorbandwidthstate"
	"cdn-go/app/admin/service/internal/data/ent/monitordnsfence"
	"cdn-go/app/admin/service/internal/data/ent/monitortarget"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"
)

type monitorRoutingKey struct{}
type MonitorFenceTarget struct {
	ID, Revision uint64
	Paused       bool
}

func monitorReasons(t *ent.MonitorTarget) []string {
	out := []string{}
	if t.AvailabilityPaused {
		out = append(out, "AVAILABILITY")
	}
	if t.BandwidthPaused {
		out = append(out, "BANDWIDTH")
	}
	return out
}
func (r *MonitorRepo) RouteAvailable(ctx context.Context, c *ent.Client, nodeID, ipID uint64) (bool, error) {
	t, e := c.MonitorTarget.Query().Where(monitortarget.NodeIDEQ(nodeID), monitortarget.NodeIPIDEQ(ipID), monitortarget.DeletedAtIsNil()).Only(ctx)
	if ent.IsNotFound(e) {
		return true, nil
	}
	if e != nil {
		return false, e
	}
	if override, ok := ctx.Value(monitorRoutingKey{}).(map[uint64]bool); ok {
		if paused, exists := override[t.ID]; exists {
			return !paused, nil
		}
	}
	return !t.AppliedPaused, nil
}

func (r *MonitorRepo) capturePackageRouteChanges(ctx context.Context, c *ent.Client, snapshots []MonitorFenceTarget, now time.Time) ([]packageConnectionLine, error) {
	if !r.Lines.packageConnectionsConfigured() {
		return nil, nil
	}
	var groupIDs []uint64
	for _, snapshot := range snapshots {
		target, err := c.MonitorTarget.Get(ctx, snapshot.ID)
		if err != nil {
			return nil, err
		}
		if target.DeletedAt != nil || target.AppliedPaused == snapshot.Paused {
			continue
		}
		var affected []uint64
		if err = c.LineMember.Query().Where(linemember.NodeIDEQ(target.NodeID), linemember.NodeIPIDEQ(target.NodeIPID), linemember.EnabledEQ(true)).
			Select(linemember.FieldLineGroupID).Scan(ctx, &affected); err != nil {
			return nil, err
		}
		groupIDs = append(groupIDs, affected...)
	}
	return r.Lines.capturePackageConnectionLines(ctx, c, groupIDs, now)
}

func (r *MonitorRepo) applyConvergedRoutesTx(ctx context.Context, tx *ent.Tx, snapshots []MonitorFenceTarget, status string) error {
	now := r.Now()
	previous, err := r.capturePackageRouteChanges(ctx, tx.Client(), snapshots, now)
	if err != nil {
		return err
	}
	for _, snap := range snapshots {
		if err = tx.MonitorTarget.UpdateOneID(snap.ID).SetAppliedPaused(snap.Paused).SetPending(false).SetDNSStatus(status).SetLastError("").Exec(ctx); err != nil {
			return err
		}
	}
	return r.Lines.recordPackageConnectionChangesTx(ctx, tx, previous, now)
}
func (r *MonitorRepo) queueMonitorTaskTx(ctx context.Context, tx *ent.Tx, kind, key string, payload any, resourceID uint64) (uint64, error) {
	existing, e := tx.Outbox.Query().Where(outbox.EventKeyEQ(key)).Only(ctx)
	if e == nil {
		return existing.ID, nil
	}
	if !ent.IsNotFound(e) {
		return 0, e
	}
	raw := monitorJSON(payload)
	sealed, e := r.System.secrets.Seal(biz.NotificationAAD(key), raw)
	if e != nil {
		return 0, e
	}
	row, e := tx.Outbox.Create().SetType(kind).SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Now()).Save(ctx)
	if e != nil {
		return 0, e
	}
	if e = RecordSystemTaskTx(ctx, tx, row, biz.TaskOptions{Name: "监控可靠动作", ResourceType: "monitor", ResourceID: fmt.Sprint(resourceID)}); e != nil {
		return 0, e
	}
	return row.ID, nil
}
func (r *MonitorRepo) queueConvergenceTx(ctx context.Context, tx *ent.Tx, t *ent.MonitorTarget, event string) error {
	desired := t.AvailabilityPaused || t.BandwidthPaused
	if !t.Pending && event == "RECONCILE" {
		return nil
	}
	setting, e := r.ensureSetting(ctx, tx.Client())
	if e != nil {
		return e
	}
	if event == "RECONCILE" {
		waiting, e := convergenceWaitingTx(ctx, tx, t, setting.ConfigurationVersion)
		if e != nil || waiting {
			return e
		}
	}
	log, e := tx.MonitorSwitchLog.Create().SetTargetID(t.ID).SetNodeID(t.NodeID).SetNodeIPID(t.NodeIPID).SetIP(t.IP).SetEvent(event).SetPauseReasons(monitorReasons(t)).SetDesiredPaused(desired).SetConfigurationVersion(setting.ConfigurationVersion).SetTargetRevision(t.Revision).Save(ctx)
	if e != nil {
		return e
	}
	if !t.Pending {
		if e = tx.MonitorSwitchLog.UpdateOne(log).SetDNSStatus("OBSERVED").Exec(ctx); e != nil {
			return e
		}
		return r.queueMonitorNoticesTx(ctx, tx, log, setting)
	}
	job, e := r.queueMonitorTaskTx(ctx, tx, biz.MonitorConvergeTask, fmt.Sprintf("monitor:converge:%d", log.ID), struct {
		LogID uint64 `json:"log_id"`
	}{log.ID}, t.ID)
	if e != nil {
		return e
	}
	if e = tx.MonitorSwitchLog.UpdateOne(log).SetOutboxID(job).Exec(ctx); e != nil {
		return e
	}
	if slices.Contains([]string{"FAILED", "RECOVERED", "BANDWIDTH", "BANDWIDTH_RECOVERED"}, event) {
		return r.queueMonitorNoticesTx(ctx, tx, log, setting)
	}
	return nil
}
func (r *MonitorRepo) monitorEligible(ctx context.Context, c *ent.Client, t *ent.MonitorTarget, s *ent.MonitorSetting) error {
	if t.DeletedAt != nil {
		return &biz.TaskCancellation{Reason: "MONITOR_TARGET_DELETED"}
	}
	if s.DNSAutoSwitchEnabled == nil || !*s.DNSAutoSwitchEnabled {
		return &biz.TaskDeferred{Reason: "MONITOR_SWITCH_DISABLED", Delay: 5 * time.Second}
	}
	if t.Withdrawn {
		return nil
	}
	if t.BandwidthRevoked && !t.BandwidthPaused {
		n, e := nodeRow(ctx, c, t.NodeID)
		if e != nil {
			return e
		}
		b, e := c.MonitorBandwidthState.Query().Where(monitorbandwidthstate.NodeIDEQ(t.NodeID)).Only(ctx)
		if e != nil && !ent.IsNotFound(e) {
			return e
		}
		if n.BandwidthLimitBps == 0 || b != nil && b.ConsecutiveThreshold == nil {
			return nil
		}
	}
	ready, e := r.targetQuorumReady(ctx, c, t)
	if e != nil {
		return e
	}
	if !ready || t.QualifiedAt == nil || (s.EnabledAt != nil && !t.QualifiedAt.After(*s.EnabledAt)) {
		return &biz.TaskDeferred{Reason: "MONITOR_EVIDENCE_WAIT", Delay: 5 * time.Second}
	}
	if t.BandwidthPaused {
		b, e := c.MonitorBandwidthState.Query().Where(monitorbandwidthstate.NodeIDEQ(t.NodeID)).Only(ctx)
		if e != nil {
			return e
		}
		if b.QualifiedAt == nil || s.EnabledAt != nil && !b.QualifiedAt.After(*s.EnabledAt) {
			return &biz.TaskDeferred{Reason: "MONITOR_EVIDENCE_WAIT", Delay: 5 * time.Second}
		}
	}
	return nil
}

// GuardDNS is called at each provider write preflight, after the ordinary inventory/lease/generation fences.
// Existing intents bypass prepareDNSWrite and therefore remain eligible for read-only recovery while the gate is off.
func (r *MonitorRepo) GuardDNS(ctx context.Context, c *ent.Client, task *ent.DNSRecordTask) error {
	fence, e := c.MonitorDNSFence.Query().Where(monitordnsfence.OutboxIDEQ(task.OutboxID)).Only(ctx)
	if ent.IsNotFound(e) {
		return nil
	}
	if e != nil {
		return e
	}
	s, e := r.setting(ctx, c)
	if e != nil {
		return e
	}
	if s.ConfigurationVersion != fence.ConfigurationVersion {
		return &biz.TaskCancellation{Reason: "MONITOR_CONFIGURATION_SUPERSEDED"}
	}
	var targets []MonitorFenceTarget
	if e = json.Unmarshal(fence.TargetsJSON, &targets); e != nil {
		return e
	}
	for _, snapshot := range targets {
		t, e := c.MonitorTarget.Get(ctx, snapshot.ID)
		if e != nil {
			return e
		}
		if t.Revision != snapshot.Revision || (t.AvailabilityPaused || t.BandwidthPaused) != snapshot.Paused {
			return &biz.TaskCancellation{Reason: "MONITOR_JUDGEMENT_SUPERSEDED"}
		}
		if e = r.monitorEligible(ctx, c, t, s); e != nil {
			return e
		}
	}
	return nil
}
func (r *MonitorRepo) ExecuteConvergence(ctx context.Context, job *biz.TaskJob) error {
	raw, e := r.System.LoadTaskPayload(ctx, job)
	if e != nil {
		return e
	}
	defer clear(raw)
	var payload struct {
		LogID uint64 `json:"log_id"`
	}
	if e = json.Unmarshal(raw, &payload); e != nil {
		return e
	}
	var afterCommit error
	e = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		log, e := tx.MonitorSwitchLog.Get(ctx, payload.LogID)
		if e != nil {
			return e
		}
		if log.OutboxID == nil || *log.OutboxID != job.ID {
			return biz.MonitorFailure("INVALID_TASK")
		}
		s, e := r.setting(ctx, tx.Client())
		if e != nil {
			return e
		}
		target, e := tx.MonitorTarget.Get(ctx, log.TargetID)
		if e != nil {
			return e
		}
		if log.ConfigurationVersion != s.ConfigurationVersion || log.TargetRevision != target.Revision || log.DesiredPaused != (target.AvailabilityPaused || target.BandwidthPaused) {
			return &biz.TaskCancellation{Reason: "MONITOR_JUDGEMENT_SUPERSEDED"}
		}
		if len(log.DNSTaskIds) > 0 {
			pending := false
			applied := map[uint64]MonitorFenceTarget{}
			for _, id := range log.DNSTaskIds {
				task, e := tx.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(id)).Only(ctx)
				if e != nil {
					return e
				}
				state, e := tx.DNSRecordState.Get(ctx, task.StateID)
				if e != nil {
					return e
				}
				if state.DesiredGeneration != task.Generation {
					return &biz.TaskCancellation{Reason: "MONITOR_DNS_SUPERSEDED"}
				}
				o, e := tx.Outbox.Get(ctx, id)
				if e != nil {
					return e
				}
				if o.Status == outbox.StatusFAILED {
					return biz.MonitorFailure("DNS_FAILED")
				}
				if o.Status == outbox.StatusCANCELLED {
					return &biz.TaskCancellation{Reason: "MONITOR_DNS_CANCELLED"}
				}
				if state.ReadbackGeneration != task.Generation {
					pending = true
				}
				fence, e := tx.MonitorDNSFence.Query().Where(monitordnsfence.OutboxIDEQ(id)).Only(ctx)
				if e != nil {
					return e
				}
				var snapshots []MonitorFenceTarget
				if e = json.Unmarshal(fence.TargetsJSON, &snapshots); e != nil {
					return e
				}
				for _, v := range snapshots {
					applied[v.ID] = v
				}
			}
			if pending {
				if e = r.monitorEligible(ctx, tx.Client(), target, s); e != nil {
					return e
				}
				return &biz.TaskDeferred{Reason: "MONITOR_DNS_READBACK_WAIT", Delay: 5 * time.Second}
			}
			if e = r.applyConvergedRoutesTx(ctx, tx, slices.Collect(maps.Values(applied)), "VERIFIED"); e != nil {
				return e
			}
			return tx.MonitorSwitchLog.UpdateOne(log).SetDNSStatus("VERIFIED").SetErrorCode("").Exec(ctx)
		}
		if e = r.monitorEligible(ctx, tx.Client(), target, s); e != nil {
			return e
		}
		related, e := tx.LineMember.Query().Where(linemember.NodeIDEQ(target.NodeID), linemember.NodeIPIDEQ(target.NodeIPID)).All(ctx)
		if e != nil {
			return e
		}
		groupIDs := []uint64{}
		for _, m := range related {
			if !slices.Contains(groupIDs, m.LineGroupID) {
				groupIDs = append(groupIDs, m.LineGroupID)
			}
		}
		slices.Sort(groupIDs)
		routing := map[uint64]bool{}
		snapshots := []MonitorFenceTarget{}
		candidates, e := tx.MonitorTarget.Query().Where(monitortarget.DeletedAtIsNil()).Order(monitortarget.ByID()).All(ctx)
		if e != nil {
			return e
		}
		for _, t := range candidates {
			if !t.Pending && t.ID != target.ID {
				continue
			}
			if t.ID != target.ID {
				related, e := tx.LineMember.Query().Where(linemember.NodeIDEQ(t.NodeID), linemember.NodeIPIDEQ(t.NodeIPID), linemember.LineGroupIDIn(groupIDs...)).Exist(ctx)
				if e != nil {
					return e
				}
				if !related {
					continue
				}
			}
			if e = r.monitorEligible(ctx, tx.Client(), t, s); e != nil {
				if t.ID == target.ID {
					return e
				}
				continue
			}
			routing[t.ID] = t.AvailabilityPaused || t.BandwidthPaused
			snapshots = append(snapshots, MonitorFenceTarget{ID: t.ID, Revision: t.Revision, Paused: routing[t.ID]})
		}
		planCtx := context.WithValue(ctx, monitorRoutingKey{}, routing)
		taskIDs := []uint64{}
		previousRows, e := tx.DNSRecordState.Query().All(ctx)
		if e != nil {
			return e
		}
		previous := map[uint64]uint64{}
		for _, v := range previousRows {
			previous[v.ID] = v.DesiredGeneration
		}
		hasDNSTarget := false
		for _, id := range groupIDs {
			g, e := tx.LineGroup.Get(ctx, id)
			if e != nil {
				return e
			}
			members, e := r.Lines.Members(planCtx, tx.Client(), id, 0)
			if e != nil {
				return e
			}
			states, publishes, e := r.Lines.ReconcileTx(planCtx, tx, g, members, nil)
			if e != nil {
				return e
			}
			hasDNSTarget = hasDNSTarget || publishes
			for _, state := range states {
				if state.ReadbackGeneration == state.DesiredGeneration {
					continue
				}
				exists, e := tx.MonitorDNSFence.Query().Where(monitordnsfence.OutboxIDEQ(state.TaskID)).Exist(ctx)
				if e != nil {
					return e
				}
				if !exists && previous[state.ID] == state.DesiredGeneration {
					continue
				}
				if !slices.Contains(taskIDs, state.TaskID) {
					taskIDs = append(taskIDs, state.TaskID)
				}
				if !exists {
					if e = tx.MonitorDNSFence.Create().SetOutboxID(state.TaskID).SetConfigurationVersion(s.ConfigurationVersion).SetGateRevision(s.Revision).SetTargetsJSON(monitorJSON(snapshots)).Exec(ctx); e != nil {
						return e
					}
				}
			}
		}
		if e = tx.MonitorSwitchLog.UpdateOne(log).SetLineGroupIds(groupIDs).SetDNSTaskIds(taskIDs).Exec(ctx); e != nil {
			return e
		}
		if len(taskIDs) == 0 {
			status := "NO_DNS_MEMBERSHIP"
			if len(groupIDs) > 0 {
				status = "NO_DNS_TARGET"
			}
			if hasDNSTarget {
				status = "VERIFIED"
			}
			if e = r.applyConvergedRoutesTx(ctx, tx, snapshots, status); e != nil {
				return e
			}
			return tx.MonitorSwitchLog.UpdateOne(log).SetDNSStatus(status).Exec(ctx)
		}
		afterCommit = &biz.TaskDeferred{Reason: "MONITOR_DNS_READBACK_WAIT", Delay: 5 * time.Second}
		return nil
	})
	if e != nil {
		return e
	}
	return afterCommit
}
