package data

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

const (
	packageSwitchTaskCancelled = "PACKAGE_SWITCH_TASK_CANCELLED"
	packageSwitchSuperseded    = "PACKAGE_SWITCH_SUPERSEDED"
	packageSwitchExpired       = "PACKAGE_SWITCH_EXPIRED"
)

func packageSwitchJobKey(changeID, generation uint64) string {
	return fmt.Sprintf("package-switch:%d:%d", changeID, generation)
}

func parsePackageSwitchJobKey(key string) (changeID, generation uint64, ok bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 3 || parts[0] != "package-switch" {
		return 0, 0, false
	}
	changeID, changeErr := strconv.ParseUint(parts[1], 10, 64)
	generation, generationErr := strconv.ParseUint(parts[2], 10, 64)
	return changeID, generation, changeErr == nil && generationErr == nil &&
		biz.ValidNodeID(changeID) && biz.ValidNodeID(generation) && key == packageSwitchJobKey(changeID, generation)
}

type packageSwitchTask struct {
	change *ent.PackageChange
	sold   *ent.UserPackage
	state  packageSwitchState
}

// A nil change denotes a superseded generation. An exact match also ties
// the outbox lease to the settled package and its immutable target snapshot.
func loadPackageSwitchTask(ctx context.Context, c *ent.Client, row *ent.Outbox, meta *ent.SystemTask) (packageSwitchTask, error) {
	var task packageSwitchTask
	id, generation, ok := parsePackageSwitchJobKey(row.EventKey)
	if !ok || row.Type != biz.PackageSwitchJob || meta.Type != row.Type || meta.OutboxID != row.ID || meta.IdempotencyKey != row.EventKey {
		return task, packageSwitchInvalidState()
	}
	change, err := c.PackageChange.Get(ctx, id)
	if ent.IsNotFound(err) {
		return task, nil
	}
	if err != nil {
		return task, err
	}
	if change.SwitchGeneration != generation || change.SwitchJobID != row.ID {
		return task, nil
	}
	if meta.ResourceType != "user_package" || meta.ResourceID != strconv.FormatUint(change.UserPackageID, 10) {
		return task, packageSwitchInvalidState()
	}
	state, err := readPackageSwitchState(change)
	if err != nil {
		return task, err
	}
	task = packageSwitchTask{change: change, state: state}
	// After completion, the package may already have another settled change.
	if task.done() {
		return task, nil
	}
	sold, err := readUserPackage(ctx, c, change.UserPackageID, 0)
	if err != nil {
		return task, err
	}
	if change.UserID != sold.UserID || change.NewLineGroupID != sold.LineGroupID ||
		backupLineValue(change.NewBackupLineGroupID) != backupLineValue(sold.BackupLineGroupID) || change.NewLineFqdn != sold.LineFqdn {
		return task, packageSwitchInvalidState()
	}
	if (sold.Status == userpackage.StatusDELETED) != (change.Status == packagechange.StatusCANCELLED) {
		return packageSwitchTask{}, nil
	}
	task.sold = sold
	return task, nil
}

func packageSwitchInvalidState() error {
	return kerrors.InternalServer("PACKAGE_SWITCH_STATE_INVALID", "套餐线路切换状态无效")
}

func (t packageSwitchTask) done() bool {
	return t.state.Phase == packageSwitchComplete &&
		(t.change.Status == packagechange.StatusCOMPLETED || t.change.Status == packagechange.StatusCANCELLED && !t.change.CleanupPending)
}

func (t packageSwitchTask) expired(now time.Time) bool {
	return t.change.Status != packagechange.StatusCANCELLED &&
		(t.change.SwitchPausedAt != nil || t.sold.Status == userpackage.StatusEXPIRED || !now.Before(t.sold.ExpiresAt))
}

func (t packageSwitchTask) failureClock(now time.Time) time.Time {
	return now.Add(-time.Duration(max(t.state.FailurePauseNanoseconds, 0)))
}

func (t packageSwitchTask) lastError(ctx context.Context, tx *ent.Tx, reason string, terminal bool) error {
	if t.change == nil || t.done() {
		return nil
	}
	u := tx.PackageChange.UpdateOne(t.change).SetLastError(reason)
	if terminal && t.change.Status != packagechange.StatusCANCELLED {
		u.SetStatus(packagechange.StatusFAILED)
	}
	return u.Exec(ctx)
}

// This parks the current lease. Renewal supersedes it with a fresh generation
// and carries forward the failure budget accumulated before the expiry.
func parkExpiredPackageSwitch(ctx context.Context, tx *ent.Tx, row *ent.Outbox, sold *ent.UserPackage, now time.Time) error {
	next := sold.CnameDeleteAfter
	if !now.Before(next) {
		next = now.Add(time.Minute)
	}
	return tx.Outbox.UpdateOne(row).SetStatus(outbox.StatusRETRY).ClearLeaseUntil().SetLastError(packageSwitchExpired).
		SetNextAttemptAt(next).AddRevision(1).Exec(ctx)
}

func settlePackageSwitchTask(ctx context.Context, tx *ent.Tx, row *ent.Outbox, meta *ent.SystemTask, task packageSwitchTask, now time.Time) (bool, error) {
	switch {
	case task.change == nil:
		return true, finishTaskState(ctx, tx, row, now, string(outbox.StatusCANCELLED), packageSwitchSuperseded)
	case task.done():
		return true, finishTaskState(ctx, tx, row, now, string(outbox.StatusSUCCEEDED), "")
	case task.expired(now) && meta.CancelRequestedAt == nil:
		return true, parkExpiredPackageSwitch(ctx, tx, row, task.sold, now)
	default:
		return false, nil
	}
}
