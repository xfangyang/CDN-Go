package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/app/admin/service/internal/data/ent/monitordnsfence"
	"cdn-go/app/admin/service/internal/data/ent/monitorswitchlog"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"context"
	"encoding/json"
	"reflect"
	"slices"
)

// Actual readback is an observation, independent of whether a later gate/configuration still authorizes another write.
// It updates the applied fact only after every still-current record in this immutable plan is confirmed.
func (r *MonitorRepo) ConfirmDNSReadback(ctx context.Context, tx *ent.Tx, task *ent.DNSRecordTask) error {
	fence, e := tx.MonitorDNSFence.Query().Where(monitordnsfence.OutboxIDEQ(task.OutboxID)).Only(ctx)
	if ent.IsNotFound(e) {
		return nil
	}
	if e != nil {
		return e
	}
	state, e := tx.DNSRecordState.Get(ctx, task.StateID)
	if e != nil {
		return e
	}
	if state.DesiredGeneration != task.Generation || state.ReadbackGeneration != task.Generation {
		return nil // A repeated historical receipt cannot roll back a newer applied generation.
	}
	logs, e := tx.MonitorSwitchLog.Query().Where(monitorswitchlog.ConfigurationVersionEQ(fence.ConfigurationVersion)).All(ctx)
	if e != nil {
		return e
	}
	sourceLogs := []*ent.MonitorSwitchLog{}
	for _, log := range logs {
		if slices.Contains(log.DNSTaskIds, task.OutboxID) {
			if log.DNSStatus == "VERIFIED" {
				return nil
			} // This complete plan was already consumed, including same-generation successors.
			sourceLogs = append(sourceLogs, log)
		}
	}
	if len(sourceLogs) == 0 {
		return biz.MonitorFailure("INVALID_TASK")
	}
	var snapshots []MonitorFenceTarget
	if e = json.Unmarshal(fence.TargetsJSON, &snapshots); e != nil {
		return e
	}
	peers, e := tx.MonitorDNSFence.Query().Where(monitordnsfence.ConfigurationVersionEQ(fence.ConfigurationVersion)).All(ctx)
	if e != nil {
		return e
	}
	for _, peer := range peers {
		var other []MonitorFenceTarget
		if e = json.Unmarshal(peer.TargetsJSON, &other); e != nil {
			return e
		}
		if !reflect.DeepEqual(other, snapshots) {
			continue
		}
		t, e := tx.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(peer.OutboxID)).Only(ctx)
		if e != nil {
			return e
		}
		state, e := tx.DNSRecordState.Get(ctx, t.StateID)
		if e != nil {
			return e
		}
		if state.DesiredGeneration != t.Generation {
			continue
		}
		if state.ReadbackGeneration != t.Generation {
			return nil
		}
	}
	now := r.Now()
	previous, e := r.capturePackageRouteChanges(ctx, tx.Client(), snapshots, now)
	if e != nil {
		return e
	}
	for _, snapshot := range snapshots {
		t, e := tx.MonitorTarget.Get(ctx, snapshot.ID)
		if e != nil {
			return e
		}
		if t.DeletedAt != nil {
			continue
		}
		pending := (t.AvailabilityPaused || t.BandwidthPaused) != snapshot.Paused
		status := "VERIFIED"
		if pending {
			status = "PENDING"
		}
		t, e = tx.MonitorTarget.UpdateOne(t).SetAppliedPaused(snapshot.Paused).SetPending(pending).SetDNSStatus(status).SetLastError("").Save(ctx)
		if e != nil {
			return e
		}
		if pending {
			if e = r.ensurePendingConvergenceTx(ctx, tx, t); e != nil {
				return e
			}
		}
	}
	for _, log := range sourceLogs {
		if e = tx.MonitorSwitchLog.UpdateOne(log).SetDNSStatus("VERIFIED").SetErrorCode("").Exec(ctx); e != nil {
			return e
		}
	}
	return r.Lines.recordPackageConnectionChangesTx(ctx, tx, previous, now)
}

// A previously uncertain effect may become known after the last policy was withdrawn.
// Keep a current durable successor without requiring a new, now nonexistent probe round.
func (r *MonitorRepo) ensurePendingConvergenceTx(ctx context.Context, tx *ent.Tx, t *ent.MonitorTarget) error {
	s, e := r.setting(ctx, tx.Client())
	if e != nil {
		return e
	}
	waiting, e := convergenceWaitingTx(ctx, tx, t, s.ConfigurationVersion)
	if e != nil || waiting {
		return e
	}
	event := "RECONCILE"
	if t.Withdrawn {
		event = "CONFIGURATION_WITHDRAWN"
	} else if t.BandwidthRevoked {
		event = "BANDWIDTH_WITHDRAWN"
	}
	return r.queueConvergenceTx(ctx, tx, t, event)
}

// convergenceWaitingTx reports whether this judgement already has a task that will still run.
// R-MON-03：同一判断已有待执行的切换任务时，不再每轮追加一条切换记录。
func convergenceWaitingTx(ctx context.Context, tx *ent.Tx, t *ent.MonitorTarget, configuration uint64) (bool, error) {
	logs, e := tx.MonitorSwitchLog.Query().Where(monitorswitchlog.TargetIDEQ(t.ID), monitorswitchlog.TargetRevisionEQ(t.Revision), monitorswitchlog.ConfigurationVersionEQ(configuration), monitorswitchlog.DesiredPausedEQ(t.AvailabilityPaused || t.BandwidthPaused), monitorswitchlog.OutboxIDNotNil()).All(ctx)
	if e != nil {
		return false, e
	}
	for _, log := range logs {
		task, e := tx.Outbox.Get(ctx, *log.OutboxID)
		if e != nil {
			return false, e
		}
		if task.Status == outbox.StatusPENDING || task.Status == outbox.StatusRETRY || task.Status == outbox.StatusRUNNING {
			return true, nil
		}
	}
	return false, nil
}
