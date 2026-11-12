package data

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

const packageSwitchPollDelay = 5 * time.Second

// ExecutePackageSwitch performs one fenced step. Waiting for an applied
// generation, exact DNS readback or a cache deadline releases the lease.
func (r *UserPackageRepo) ExecutePackageSwitch(ctx context.Context, job *biz.TaskJob) error {
	if job == nil || job.Kind != biz.PackageSwitchJob || !biz.ValidNodeID(job.ID) {
		return packageChangeInvalid()
	}
	var outcome error
	err := r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := lockOutboxTaskRow(ctx, tx, r.dns.Nodes.driver, job.ID)
		if err != nil {
			return err
		}
		now := r.dns.Nodes.Now().UTC()
		if row.Type != job.Kind || row.Status != outbox.StatusRUNNING || row.Revision != job.Revision ||
			row.LeaseUntil == nil || !now.Before(*row.LeaseUntil) {
			return biz.CustomerError("TASK_LEASE_LOST")
		}
		meta, err := tx.SystemTask.Get(ctx, row.ID)
		if err != nil {
			return err
		}
		task, err := loadPackageSwitchTask(ctx, tx.Client(), row, meta)
		if err != nil {
			return err
		}
		if task.change == nil {
			return &biz.TaskCancellation{Reason: packageSwitchSuperseded}
		}
		if task.done() {
			return nil
		}
		if meta.CancelRequestedAt != nil {
			return &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
		}
		if task.expired(now) {
			outcome = &biz.TaskDeferred{Reason: packageSwitchExpired, Delay: time.Minute}
			return pausePackageSwitchRun(ctx, tx, task.change, task.sold.ExpiresAt)
		}
		state := task.state
		before, err := json.Marshal(state)
		if err != nil {
			return err
		}
		outcome, err = r.stepPackageSwitch(ctx, tx, task, &state, now)
		if err != nil {
			return err
		}
		finished := r.dns.Nodes.Now().UTC()
		if !finished.Before(*row.LeaseUntil) {
			return biz.CustomerError("TASK_LEASE_LOST")
		}
		if task.expired(finished) {
			// Discard queued work if this step crossed the actual expiry.
			return &biz.TaskDeferred{Reason: packageSwitchExpired, Delay: time.Minute}
		}
		after, err := json.Marshal(state)
		if err != nil || bytes.Equal(before, after) {
			return err
		}
		cancelled := task.change.Status == packagechange.StatusCANCELLED
		u := tx.PackageChange.UpdateOne(task.change).SetSwitchStateJSON(after).
			SetStatus(packageSwitchStatus(state.Phase, cancelled)).SetCleanupPending(cancelled && state.Phase != packageSwitchComplete)
		if state.Phase != task.state.Phase {
			u.SetLastError("")
		}
		return u.Exec(ctx)
	})
	if err != nil {
		return err
	}
	return outcome
}

// The first result is reported after commit. The second rolls back the step.
func (r *UserPackageRepo) stepPackageSwitch(ctx context.Context, tx *ent.Tx, task packageSwitchTask, state *packageSwitchState, now time.Time) (error, error) {
	switch state.Phase {
	case packageSwitchPublishing, packageSwitchDNS:
		return r.advancePackageSwitchTarget(ctx, tx, task, state, now)
	case packageSwitchDraining:
		if now.Before(state.DrainUntil) {
			return &biz.TaskDeferred{Reason: "PACKAGE_SWITCH_DRAINING", Delay: min(time.Minute, max(time.Second, state.DrainUntil.Sub(now)))}, nil
		}
		state.Phase = packageSwitchWithdrawing
		return packageSwitchWait("PACKAGE_SWITCH_WITHDRAWAL_WAIT"), withdrawPackageSwitchConfigTx(ctx, tx, task.change, state, false, now)
	case packageSwitchWithdrawing, packageSwitchCancelCleanup:
		return r.finishPackageSwitchWithdrawal(ctx, tx, task, state, now)
	default:
		return nil, packageSwitchInvalidState()
	}
}

func packageSwitchWait(reason string) *biz.TaskDeferred {
	return &biz.TaskDeferred{Reason: reason, Delay: packageSwitchPollDelay}
}

func (r *UserPackageRepo) advancePackageSwitchTarget(ctx context.Context, tx *ent.Tx, task packageSwitchTask, state *packageSwitchState, now time.Time) (error, error) {
	if state.PublishStartedAt.IsZero() || task.change.Mode != packagechange.ModePRIMARY && task.change.Mode != packagechange.ModeBACKUP {
		return nil, packageSwitchInvalidState()
	}
	previous := state.Config
	if err := refreshPackageSwitchConfigTx(ctx, tx, task.change, state, now); err != nil {
		return nil, err
	}
	if state.Phase == packageSwitchDNS && (!maps.Equal(previous.Required, state.Config.Required) ||
		!slices.Equal(previous.OldNodes, state.Config.OldNodes) || !slices.Equal(previous.AllNodes, state.Config.AllNodes)) {
		// Commit newly requested config before any provider read can fail.
		return packageSwitchWait("PACKAGE_SWITCH_CONFIG_WAIT"), nil
	}
	evidence, err := packageSwitchResults(ctx, tx.Client(), state.Config.Required, now)
	if err != nil {
		return nil, err
	}
	allApplied := packageSwitchAllApplied(state.Config.Required, evidence)
	var onlineApplied bool
	for id := range state.Config.Required {
		proof := evidence[id]
		onlineApplied = onlineApplied || proof.Applied && proof.Online
	}
	if !allApplied || !onlineApplied {
		if now.Before(state.PublishStartedAt.Add(packageSwitchPublishWait)) {
			forgetFailedPackageSwitchTargets(state.Config.Required, evidence)
			return packageSwitchWait("PACKAGE_SWITCH_CONFIG_WAIT"), nil
		}
		state.TimedOut = true
		if !onlineApplied {
			forgetFailedPackageSwitchTargets(state.Config.Required, evidence)
			return kerrors.Conflict("PACKAGE_SWITCH_NO_READY_TARGET", "目标线路没有已应用本轮配置的在线节点"), nil
		}
	}
	if state.Phase == packageSwitchPublishing {
		if task.change.Mode == packagechange.ModePRIMARY || state.RestoreCNAME {
			state.Phase = packageSwitchDNS
			state.DNS.NewTargetExposed = true
			return packageSwitchWait("PACKAGE_SWITCH_DNS_WAIT"), nil
		}
		state.Phase = packageSwitchWithdrawing
		return packageSwitchWait("PACKAGE_SWITCH_WITHDRAWAL_WAIT"), withdrawPackageSwitchConfigTx(ctx, tx, task.change, state, false, now)
	}
	if task.change.Mode != packagechange.ModePRIMARY && !state.RestoreCNAME {
		return nil, packageSwitchInvalidState()
	}
	confirmed, err := r.switchPackageDNS(ctx, tx, task.sold, task.change, state)
	if err != nil {
		switch kerrors.Reason(err) {
		case "PACKAGE_SWITCH_A_NOT_READY":
			// An uncovered exposed address may belong to a node with a failed
			// receipt. A later attempt must request a fresh version for it.
			forgetFailedPackageSwitchTargets(state.Config.Required, evidence)
			return err, nil
		case "PACKAGE_SWITCH_DNS_NATIVE_PENDING", "PACKAGE_SWITCH_OLD_TTL_UNKNOWN":
			return err, nil
		default:
			return nil, err
		}
	}
	if !confirmed {
		return packageSwitchWait("PACKAGE_SWITCH_DNS_WAIT"), nil
	}
	if state.DNS.ReadbackAt.IsZero() {
		return nil, packageSwitchInvalidState()
	}
	if task.change.Mode == packagechange.ModeBACKUP {
		state.Phase = packageSwitchWithdrawing
		return packageSwitchWait("PACKAGE_SWITCH_WITHDRAWAL_WAIT"), withdrawPackageSwitchConfigTx(ctx, tx, task.change, state, false, now)
	}
	if !state.DNS.PriorChecked || state.DNS.PriorTTLSeconds < 0 || state.DNS.PriorTTLSeconds > math.MaxUint32 {
		return nil, packageSwitchInvalidState()
	}
	state.DrainUntil = state.DNS.ReadbackAt.Add(max(packageSwitchPublishWait, time.Duration(state.DNS.PriorTTLSeconds)*time.Second))
	state.Phase = packageSwitchDraining
	return packageSwitchWait("PACKAGE_SWITCH_DRAINING"), nil
}

func packageSwitchAllApplied(required map[uint64]uint64, evidence map[uint64]packageSwitchNodeEvidence) bool {
	for id := range required {
		if !evidence[id].Applied {
			return false
		}
	}
	return true
}

func forgetFailedPackageSwitchTargets(required map[uint64]uint64, evidence map[uint64]packageSwitchNodeEvidence) bool {
	var failed bool
	for id := range required {
		if evidence[id].Failed {
			delete(required, id)
			failed = true
		}
	}
	return failed
}

func (r *UserPackageRepo) finishPackageSwitchWithdrawal(ctx context.Context, tx *ent.Tx, task packageSwitchTask, state *packageSwitchState, now time.Time) (error, error) {
	cancelled := state.Phase == packageSwitchCancelCleanup
	if err := withdrawPackageSwitchConfigTx(ctx, tx, task.change, state, cancelled, now); err != nil {
		return nil, err
	}
	evidence, err := packageSwitchResults(ctx, tx.Client(), state.Withdrawal, now)
	if err != nil {
		return nil, err
	}
	if forgetFailedPackageSwitchTargets(state.Withdrawal, evidence) {
		return kerrors.Conflict("PACKAGE_SWITCH_WITHDRAWAL_FAILED", "旧线路配置撤回失败"), nil
	}
	if !packageSwitchAllApplied(state.Withdrawal, evidence) {
		return packageSwitchWait("PACKAGE_SWITCH_WITHDRAWAL_WAIT"), nil
	}
	if cancelled {
		clean, err := r.packageSwitchDNSCleaned(ctx, tx.Client(), task.sold)
		if err != nil {
			return nil, err
		}
		if !clean {
			return packageSwitchWait("PACKAGE_SWITCH_CLEANUP_WAIT"), nil
		}
	}
	state.Phase = packageSwitchComplete
	return nil, nil
}
