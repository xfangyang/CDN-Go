package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/app/admin/service/internal/data/ent/monitordnsfence"
	"cdn-go/app/admin/service/internal/data/ent/monitorswitchlog"
	"context"
	"encoding/json"
	"errors"
)

// Only persisted M405 intents receive the gate/evidence wait before claiming a new attempt.
// An existing DNS intent always reaches the normal executor's read-only recovery path.
func (r *SystemRepo) monitorTaskWaitReason(ctx context.Context, c *ent.Client, o *ent.Outbox) (string, error) {
	if o.Type != biz.MonitorConvergeTask && o.Type != biz.DNSRecordTaskType {
		return "", nil
	}
	setting, e := c.MonitorSetting.Get(ctx, 1)
	if ent.IsNotFound(e) {
		return "", nil
	}
	if e != nil {
		return "", e
	}
	targets := []MonitorFenceTarget{}
	if o.Type == biz.DNSRecordTaskType {
		fence, e := c.MonitorDNSFence.Query().Where(monitordnsfence.OutboxIDEQ(o.ID)).Only(ctx)
		if ent.IsNotFound(e) {
			return "", nil
		}
		if e != nil {
			return "", e
		}
		if fence.ConfigurationVersion != setting.ConfigurationVersion {
			return "", nil
		}
		task, e := c.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(o.ID)).Only(ctx)
		if e != nil {
			return "", e
		}
		state, e := c.DNSRecordState.Get(ctx, task.StateID)
		if e != nil {
			return "", e
		}
		if state.IntentGeneration != 0 || state.ReadbackGeneration == state.DesiredGeneration || state.DesiredGeneration != task.Generation {
			return "", nil
		}
		if e = json.Unmarshal(fence.TargetsJSON, &targets); e != nil {
			return "", e
		}
	} else {
		log, e := c.MonitorSwitchLog.Query().Where(monitorswitchlog.OutboxIDEQ(o.ID)).Only(ctx)
		if e != nil {
			return "", e
		}
		if len(log.DNSTaskIds) > 0 || log.ConfigurationVersion != setting.ConfigurationVersion {
			return "", nil
		}
		targets = append(targets, MonitorFenceTarget{ID: log.TargetID, Revision: log.TargetRevision, Paused: log.DesiredPaused})
	}
	nodes := NewNodeRepo(c, r.driver, nil)
	nodes.Now = r.Now
	monitor := NewMonitorRepo(nodes, r, nil)
	for _, snapshot := range targets {
		t, e := c.MonitorTarget.Get(ctx, snapshot.ID)
		if e != nil {
			return "", e
		}
		if t.Revision != snapshot.Revision || (t.AvailabilityPaused || t.BandwidthPaused) != snapshot.Paused {
			return "", nil
		}
		if e = monitor.monitorEligible(ctx, c, t, setting); e != nil {
			var wait *biz.TaskDeferred
			if errors.As(e, &wait) {
				return wait.Reason, nil
			}
			var stop *biz.TaskCancellation
			if errors.As(e, &stop) {
				return "", nil
			}
			return "", e
		}
	}
	return "", nil
}
