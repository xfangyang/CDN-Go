package data

import (
	"context"
	"encoding/json"
	"time"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

const (
	packageSwitchPublishing    = "PUBLISHING"
	packageSwitchDNS           = "SWITCHING_DNS"
	packageSwitchDraining      = "DRAINING"
	packageSwitchWithdrawing   = "WITHDRAWING"
	packageSwitchCancelCleanup = "CANCEL_CLEANUP"
	packageSwitchComplete      = "COMPLETE"
)

const packageSwitchPublishWait = 10 * time.Minute

// The switch runs independently of the immutable financial snapshot.
// R-PKG-20, U-087, U-088, U-090.
type packageSwitchState struct {
	Phase                   string                `json:"phase"`
	PublishStartedAt        time.Time             `json:"publishStartedAt"`
	Config                  packageSwitchConfig   `json:"config"`
	Withdrawal              map[uint64]uint64     `json:"withdrawal,omitempty"`
	DNS                     packageSwitchDNSState `json:"dns"`
	DrainUntil              time.Time             `json:"drainUntil,omitempty"`
	TimedOut                bool                  `json:"timedOut,omitempty"`
	RestoreCNAME            bool                  `json:"restoreCname,omitempty"`
	FailurePauseNanoseconds int64                 `json:"failurePauseNanoseconds,omitempty"`
}

type packageSwitchConfig struct {
	OldNodes []uint64          `json:"oldNodes,omitempty"`
	AllNodes []uint64          `json:"allNodes,omitempty"`
	Required map[uint64]uint64 `json:"required"`
}

type packageSwitchNodeEvidence struct {
	Applied bool
	Online  bool
	Failed  bool
}

type packageSwitchDNSState struct {
	RetryFailedNative bool      `json:"retryFailedNative,omitempty"`
	NewTargetExposed  bool      `json:"newTargetExposed,omitempty"`
	Generation        uint64    `json:"generation,omitempty"`
	PriorChecked      bool      `json:"priorChecked,omitempty"`
	PriorTTLSeconds   int64     `json:"priorTtlSeconds,omitempty"`
	ReadbackAt        time.Time `json:"readbackAt,omitempty"`
	ExposedIPs        []string  `json:"exposedIps,omitempty"`
}

func readPackageSwitchState(change *ent.PackageChange) (packageSwitchState, error) {
	var state packageSwitchState
	if err := json.Unmarshal(change.SwitchStateJSON, &state); err != nil {
		return state, err
	}
	switch state.Phase {
	case packageSwitchPublishing, packageSwitchDNS, packageSwitchDraining, packageSwitchWithdrawing,
		packageSwitchCancelCleanup, packageSwitchComplete:
		return state, nil
	default:
		return state, kerrors.InternalServer("PACKAGE_SWITCH_STATE_INVALID", "套餐线路切换状态无效")
	}
}

func activePackageSwitch(ctx context.Context, c *ent.Client, id uint64) (*ent.PackageChange, error) {
	change, err := c.PackageChange.Query().Where(packagechange.UserPackageIDEQ(id), packagechange.SwitchGenerationGT(0),
		packagechange.Or(
			packagechange.StatusIn(packagechange.StatusPUBLISHING, packagechange.StatusSWITCHING_DNS, packagechange.StatusDRAINING, packagechange.StatusFAILED),
			packagechange.And(packagechange.StatusEQ(packagechange.StatusCANCELLED), packagechange.CleanupPendingEQ(true)),
		)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return change, err
}
