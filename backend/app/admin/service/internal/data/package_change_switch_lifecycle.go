package data

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

type packageSwitchBudget struct {
	firstFailedAt *time.Time
	failures      int32
	licenseWait   int64
}

// BeginTx shares the settled change transaction and the existing inventory
// fence. The first config intents and the worker lease become visible together.
func (r *UserPackageRepo) BeginTx(ctx context.Context, tx *ent.Tx, change *ent.PackageChange) error {
	if tx == nil || change == nil || change.Status != packagechange.StatusPUBLISHING || change.SwitchGeneration != 0 ||
		change.Mode != packagechange.ModePRIMARY && change.Mode != packagechange.ModeBACKUP {
		return packageChangeInvalid()
	}
	now := r.packageUsageTime()
	state := packageSwitchState{Phase: packageSwitchPublishing, PublishStartedAt: now}
	next, err := r.startPackageSwitchTx(ctx, tx, change, state, packageSwitchBudget{}, now)
	if err == nil {
		*change = *next
	}
	return err
}

func (r *UserPackageRepo) startPackageSwitchTx(ctx context.Context, tx *ent.Tx, change *ent.PackageChange, state packageSwitchState, budget packageSwitchBudget, now time.Time) (*ent.PackageChange, error) {
	if change.SwitchGeneration >= math.MaxInt64 {
		return nil, biz.UserPackageError("CONFLICT_REVISION")
	}
	if r.dns.Secrets == nil {
		return nil, biz.DNSError("KEYRING_REQUIRED")
	}
	generation := change.SwitchGeneration + 1
	key := packageSwitchJobKey(change.ID, generation)
	sealed, err := r.dns.Secrets.Seal(biz.NotificationAAD(key), []byte("{}"))
	if err != nil {
		return nil, err
	}
	row, err := tx.Outbox.Create().SetType(biz.PackageSwitchJob).SetEventKey(key).SetPayloadCiphertext(sealed).
		SetNextAttemptAt(now).SetNillableFirstFailedAt(budget.firstFailedAt).Save(ctx)
	if err != nil {
		return nil, err
	}
	if err = RecordSystemTaskTx(ctx, tx, row, biz.TaskOptions{
		Name: "套餐线路切换", ResourceType: "user_package", ResourceID: strconv.FormatUint(change.UserPackageID, 10),
	}); err != nil {
		return nil, err
	}
	if budget.failures != 0 || budget.licenseWait != 0 {
		if err = tx.SystemTask.UpdateOneID(row.ID).SetFailures(budget.failures).SetLicenseWaitNanoseconds(budget.licenseWait).Exec(ctx); err != nil {
			return nil, err
		}
	}
	status := packageSwitchStatus(state.Phase, false)
	cleanup := status == packagechange.StatusCANCELLED
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	next, err := tx.PackageChange.UpdateOne(change).SetSwitchGeneration(generation).SetSwitchJobID(row.ID).
		ClearSwitchPausedAt().SetStatus(status).SetCleanupPending(cleanup).SetLastError("").SetSwitchStateJSON(raw).Save(ctx)
	if err != nil {
		return nil, err
	}
	// Config selection can read the new phase and target union inside this transaction.
	switch state.Phase {
	case packageSwitchPublishing, packageSwitchDNS:
		err = refreshPackageSwitchConfigTx(ctx, tx, next, &state, now)
	case packageSwitchWithdrawing, packageSwitchCancelCleanup:
		err = withdrawPackageSwitchConfigTx(ctx, tx, next, &state, cleanup, now)
	default:
		return next, nil
	}
	if err != nil {
		return nil, err
	}
	raw, err = json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return tx.PackageChange.UpdateOne(next).SetSwitchStateJSON(raw).Save(ctx)
}

func packageSwitchStatus(phase string, cancelled bool) packagechange.Status {
	switch phase {
	case packageSwitchPublishing:
		return packagechange.StatusPUBLISHING
	case packageSwitchDNS:
		return packagechange.StatusSWITCHING_DNS
	case packageSwitchDraining, packageSwitchWithdrawing:
		return packagechange.StatusDRAINING
	case packageSwitchCancelCleanup:
		return packagechange.StatusCANCELLED
	case packageSwitchComplete:
		if cancelled {
			return packagechange.StatusCANCELLED
		}
		return packagechange.StatusCOMPLETED
	default:
		return packagechange.StatusFAILED
	}
}

// Switch lifecycle and task finalization both fence on the old outbox row.
// Reload the business row after acquiring it to observe any terminal result.
func (r *UserPackageRepo) lockPackageSwitchRun(ctx context.Context, tx *ent.Tx, change *ent.PackageChange) (*ent.PackageChange, *ent.Outbox, error) {
	row, err := lockOutboxTaskRow(ctx, tx, r.dns.Nodes.driver, change.SwitchJobID)
	if err != nil {
		return nil, nil, err
	}
	latest, err := tx.PackageChange.Get(ctx, change.ID)
	if err != nil {
		return nil, nil, err
	}
	if latest.SwitchJobID != row.ID || row.Type != biz.PackageSwitchJob || row.EventKey != packageSwitchJobKey(latest.ID, latest.SwitchGeneration) {
		return nil, nil, packageSwitchInvalidState()
	}
	return latest, row, nil
}

func retirePackageSwitchTask(ctx context.Context, tx *ent.Tx, row *ent.Outbox, now time.Time) error {
	if biz.TaskTerminal(string(row.Status)) {
		return nil
	}
	if err := tx.SystemTask.UpdateOneID(row.ID).SetCancelRequestedAt(now).Exec(ctx); err != nil {
		return err
	}
	return finishTaskState(ctx, tx, row, now, string(outbox.StatusCANCELLED), packageSwitchSuperseded)
}

// U-088 starts the pause at the actual term boundary even if the expiry
// sweep or renewal observes it later. FAILED and generic cancellation keep
// their terminal receipts and remember whether a subsequent retry is fresh.
func (r *UserPackageRepo) pausePackageSwitchTx(ctx context.Context, tx *ent.Tx, sold *ent.UserPackage) error {
	change, err := activePackageSwitch(ctx, tx.Client(), sold.ID)
	if err != nil || change == nil {
		return err
	}
	change, _, err = r.lockPackageSwitchRun(ctx, tx, change)
	if err != nil {
		return err
	}
	return pausePackageSwitchRun(ctx, tx, change, sold.ExpiresAt)
}

func pausePackageSwitchRun(ctx context.Context, tx *ent.Tx, change *ent.PackageChange, expiry time.Time) error {
	if change.SwitchPausedAt != nil || change.Status == packagechange.StatusCOMPLETED || change.Status == packagechange.StatusCANCELLED {
		return nil
	}
	return tx.PackageChange.UpdateOne(change).SetSwitchPausedAt(expiry.UTC()).Exec(ctx)
}

// The original order and retry history survive an expiry renewal. The new
// generation must collect fresh applied evidence before a CNAME write.
func (r *UserPackageRepo) resumePackageSwitchTx(ctx context.Context, tx *ent.Tx, sold *ent.UserPackage, now time.Time) (bool, error) {
	change, err := activePackageSwitch(ctx, tx.Client(), sold.ID)
	if err != nil || change == nil {
		return false, err
	}
	change, row, err := r.lockPackageSwitchRun(ctx, tx, change)
	if err != nil {
		return false, err
	}
	if change.Status == packagechange.StatusCOMPLETED {
		return false, nil
	}
	if biz.TaskTerminal(string(row.Status)) || change.Status == packagechange.StatusFAILED {
		return true, r.recordConfig(ctx, tx, sold, "PACKAGE_RENEWED")
	}
	if change.SwitchPausedAt == nil {
		return false, packageSwitchInvalidState()
	}
	state, err := readPackageSwitchState(change)
	if err != nil {
		return false, err
	}
	meta, err := tx.SystemTask.Get(ctx, row.ID)
	if err != nil {
		return false, err
	}
	if meta.CancelRequestedAt != nil {
		return true, r.recordConfig(ctx, tx, sold, "PACKAGE_RENEWED")
	}
	budget := packageSwitchBudget{firstFailedAt: row.FirstFailedAt, failures: meta.Failures, licenseWait: meta.LicenseWaitNanoseconds}
	if row.FirstFailedAt != nil {
		pausedAt := *change.SwitchPausedAt
		if pausedAt.Before(*row.FirstFailedAt) {
			pausedAt = *row.FirstFailedAt
		}
		state.FailurePauseNanoseconds = addTaskWaitNanoseconds(state.FailurePauseNanoseconds, now.Sub(pausedAt))
		if meta.LicenseWaitStartedAt != nil {
			budget.licenseWait = addTaskWaitNanoseconds(budget.licenseWait, pausedAt.Sub(*meta.LicenseWaitStartedAt))
		}
	}
	state = restartPackageSwitchState(state, change, now)
	if err = retirePackageSwitchTask(ctx, tx, row, now); err != nil {
		return false, err
	}
	_, err = r.startPackageSwitchTx(ctx, tx, change, state, budget, now)
	return true, err
}

func restartPackageSwitchState(state packageSwitchState, change *ent.PackageChange, now time.Time) packageSwitchState {
	state.Phase = packageSwitchPublishing
	state.PublishStartedAt = now
	state.Config.Required = nil
	state.Withdrawal = nil
	state.TimedOut = false
	state.DrainUntil = time.Time{}
	state.DNS = packageSwitchDNSState{PriorTTLSeconds: state.DNS.PriorTTLSeconds, NewTargetExposed: state.DNS.NewTargetExposed, RetryFailedNative: true}
	state.RestoreCNAME = change.Mode == packagechange.ModeBACKUP
	return state
}

// Cancelled changes hold both delivery references until their distinct cleanup
// generation verifies withdrawal and the exact native CNAME removal.
func (r *UserPackageRepo) cancelPackageSwitchTx(ctx context.Context, tx *ent.Tx, sold *ent.UserPackage, now time.Time) error {
	change, err := activePackageSwitch(ctx, tx.Client(), sold.ID)
	if err != nil || change == nil {
		return err
	}
	change, row, err := r.lockPackageSwitchRun(ctx, tx, change)
	if err != nil || change.Status == packagechange.StatusCOMPLETED || change.Status == packagechange.StatusCANCELLED {
		return err
	}
	state, err := readPackageSwitchState(change)
	if err != nil {
		return err
	}
	if err = retirePackageSwitchTask(ctx, tx, row, now); err != nil {
		return err
	}
	state.Phase, state.Withdrawal, state.FailurePauseNanoseconds = packageSwitchCancelCleanup, nil, 0
	_, err = r.startPackageSwitchTx(ctx, tx, change, state, packageSwitchBudget{}, now)
	return err
}

// RetryPackageSwitch is an inventory-fenced admin recovery of the existing
// change. The caller authenticates the administrator and checks route permission.
func (r *UserPackageRepo) RetryPackageSwitch(ctx context.Context, packageID, changeID uint64, operator uint32) (*ent.PackageChange, error) {
	if !biz.ValidNodeID(packageID) || !biz.ValidNodeID(changeID) || operator == 0 {
		return nil, packageChangeInvalid()
	}
	var next *ent.PackageChange
	err := r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		sold, err := r.lockPackageUsageRow(ctx, tx, packageID)
		if ent.IsNotFound(err) {
			return biz.UserPackageError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		change, err := activePackageSwitch(ctx, tx.Client(), sold.ID)
		if err != nil {
			return err
		}
		if change == nil || change.ID != changeID {
			return biz.UserPackageError("NOT_FOUND")
		}
		change, row, err := r.lockPackageSwitchRun(ctx, tx, change)
		if err != nil {
			return err
		}
		if row.Status != outbox.StatusFAILED && row.Status != outbox.StatusCANCELLED ||
			change.Status == packagechange.StatusCOMPLETED || change.Status == packagechange.StatusCANCELLED && !change.CleanupPending {
			return kerrors.Conflict("PACKAGE_SWITCH_RETRY_UNAVAILABLE", "当前线路切换任务不能重试")
		}
		now := r.packageUsageTime()
		if sold.Status != userpackage.StatusDELETED && !now.Before(sold.ExpiresAt) {
			return kerrors.Conflict(packageSwitchExpired, "套餐到期后需续费才能恢复切换")
		}
		state, err := readPackageSwitchState(change)
		if err != nil {
			return err
		}
		state.FailurePauseNanoseconds = 0
		if change.SwitchPausedAt != nil {
			state = restartPackageSwitchState(state, change, now)
		} else if state.Phase == packageSwitchPublishing || state.Phase == packageSwitchDNS {
			state.Phase = packageSwitchPublishing
			state.Config.Required = nil
			state.PublishStartedAt = now
			state.DNS = packageSwitchDNSState{
				PriorTTLSeconds: state.DNS.PriorTTLSeconds, NewTargetExposed: state.DNS.NewTargetExposed, RetryFailedNative: true,
			}
		}
		if change.Status == packagechange.StatusCANCELLED {
			if err = r.retryPackageSwitchDNSCleanupTx(ctx, tx, sold); err != nil {
				return err
			}
		}
		next, err = r.startPackageSwitchTx(ctx, tx, change, state, packageSwitchBudget{}, now)
		if err != nil {
			return err
		}
		return persistFinanceAudit(ctx, tx, operator, "cdn_package_change", change.ID, operationauditlog.ActionUpdate, now,
			financeAudit{Event: "PACKAGE_SWITCH_RETRY", UserID: change.UserID, OrderID: change.OrderID,
				FromStatus: string(change.Status), Status: string(next.Status), Revision: next.SwitchGeneration})
	})
	return next, err
}
