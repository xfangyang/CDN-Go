//go:build integration

package data

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/configstate"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/pkg/configbundle"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

func m512PrimaryChange(t *testing.T, f *m506Fixture, packageID uint64) *ent.PackageChange {
	t.Helper()
	target := m511Plan(t, f, "TEST ONLY M512 primary", "0", f.backup.Id, nil, 100)
	return m512SwitchApply(t, f, packageID, target.Id)
}

func m512SwitchApply(t *testing.T, f *m506Fixture, packageID, targetID uint64) *ent.PackageChange {
	t.Helper()
	repo := NewPackageChangeRepo(f.purchase, nil, f.repo)
	preview := m511Preview(t, f, repo, m511Customer, packageID, targetID, false)
	result, err := m511Apply(f, repo, m511Customer, m511Confirm(preview))
	require.NoError(t, err)
	return f.c.PackageChange.GetX(f.ctx, result.Change.ID)
}

func m512ClaimSwitch(t *testing.T, f *m506Fixture, id uint64) *biz.TaskJob {
	t.Helper()
	job, err := f.dns.repo.System.ClaimTask(f.ctx, f.dns.now, []string{biz.PackageSwitchJob})
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, id, job.ID)
	return job
}

func m512SwitchStep(t *testing.T, f *m506Fixture, id uint64) error {
	t.Helper()
	job := m512ClaimSwitch(t, f, id)
	err := f.repo.ExecutePackageSwitch(f.ctx, job)
	require.NoError(t, f.dns.repo.System.FinishTask(f.ctx, job, f.dns.now, err, ""))
	return err
}

func m512Renew(t *testing.T, f *m506Fixture, packageID uint64) {
	t.Helper()
	f.buy(t, m506Customer, &pb.PackagePurchaseSelection{Category: pb.MarketingCategory_MARKETING_CATEGORY_RENEW,
		UserPackageId: packageID, Period: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH})
}

// R-PKG-20 / R-TASK-01 / U-088: an actual failure survives renewal, expiry
// time is excluded, and an old lease cannot advance the new run. A terminal
// failure still needs the administrator even after another paid renewal.
func TestM512PostgresSwitchExpiryBudgetAndTerminalRetry(t *testing.T) {
	f := newM506(t)
	bought, _ := m511Start(t, f, "0", "")
	packageID := bought.Package.Id
	sold := f.c.UserPackage.GetX(f.ctx, packageID)
	f.publish(t, sold)
	oldCNAME := f.cname(t, sold)
	expires := bought.Package.ExpiresAt.AsTime()
	f.dns.now = expires.Add(-2 * time.Hour)
	change := m512PrimaryChange(t, f, packageID)
	require.Equal(t, packagechange.StatusPUBLISHING, change.Status)
	require.EqualValues(t, 1, change.SwitchGeneration)
	require.NotZero(t, change.SwitchJobID)
	order := f.c.Order.GetX(f.ctx, change.OrderID)

	var deferred *biz.TaskDeferred
	require.ErrorAs(t, m512SwitchStep(t, f, change.SwitchJobID), &deferred)
	require.Equal(t, "PACKAGE_SWITCH_CONFIG_WAIT", deferred.Reason)
	require.Nil(t, f.c.Outbox.GetX(f.ctx, change.SwitchJobID).FirstFailedAt)
	f.dns.now = f.dns.now.Add(packageSwitchPollDelay)
	firstFailure := f.dns.now
	old := m512ClaimSwitch(t, f, change.SwitchJobID)
	controlledFailure := errors.New("TEST_ONLY_M512_SWITCH_FAILURE")
	system := f.dns.repo.System
	require.NoError(t, system.FinishTask(f.ctx, old, firstFailure, controlledFailure, ""))
	failedAttempt := f.c.Outbox.GetX(f.ctx, old.ID)
	require.True(t, failedAttempt.NextAttemptAt.Equal(firstFailure.Add(time.Minute)), "dependency polls leave first failure backoff at one minute")
	require.EqualValues(t, 1, f.c.SystemTask.GetX(f.ctx, old.ID).Failures)

	const paused = 72 * time.Hour
	f.dns.now = expires
	job, err := system.ClaimTask(f.ctx, f.dns.now, []string{biz.PackageSwitchJob})
	require.NoError(t, err)
	require.Nil(t, job, "actual expiry gates claims even before the expiry sweep")
	require.Equal(t, packageSwitchExpired, f.c.Outbox.GetX(f.ctx, old.ID).LastError)
	require.NoError(t, f.repo.SweepExpiry(f.ctx))
	stopped := f.c.PackageChange.GetX(f.ctx, change.ID)
	require.NotNil(t, stopped.SwitchPausedAt)
	require.True(t, expires.Equal(*stopped.SwitchPausedAt))
	require.Equal(t, packagechange.StatusPUBLISHING, stopped.Status)
	f.dns.now = expires.Add(biz.PackageCNAMEGrace - time.Second)
	cleanup, err := system.ClaimTask(f.ctx, f.dns.now, []string{biz.PackageDNSJob})
	require.NoError(t, err)
	require.Nil(t, cleanup)
	require.Equal(t, oldCNAME.ProviderRecordID, f.cname(t, sold).ProviderRecordID)
	f.dns.now = expires.Add(paused)
	expired := f.c.UserPackage.GetX(f.ctx, packageID)
	require.NoError(t, f.runPackageJob(t, packageDNSCleanup, packageID, expired.DNSEpoch))
	f.drain(t)
	require.Empty(t, f.cname(t, sold).ProviderRecordID)
	require.NotContains(t, f.dns.provider.rows, oldCNAME.ProviderRecordID)

	m512Renew(t, f, packageID)
	resumed := f.c.PackageChange.GetX(f.ctx, change.ID)
	state, err := readPackageSwitchState(resumed)
	require.NoError(t, err)
	require.Equal(t, change.OrderID, resumed.OrderID)
	require.Equal(t, change.SwitchGeneration+1, resumed.SwitchGeneration)
	require.Nil(t, resumed.SwitchPausedAt)
	require.True(t, state.PublishStartedAt.Equal(f.dns.now))
	require.EqualValues(t, paused, state.FailurePauseNanoseconds)
	require.NotEqual(t, change.SwitchJobID, resumed.SwitchJobID)
	require.Equal(t, outbox.StatusCANCELLED, f.c.Outbox.GetX(f.ctx, old.ID).Status)
	require.ErrorContains(t, f.repo.ExecutePackageSwitch(f.ctx, old), "TASK_LEASE_LOST")
	newJob := f.c.Outbox.GetX(f.ctx, resumed.SwitchJobID)
	require.NotNil(t, newJob.FirstFailedAt)
	require.True(t, firstFailure.Equal(*newJob.FirstFailedAt))
	current := f.c.UserPackage.GetX(f.ctx, packageID)
	require.False(t, f.c.Outbox.Query().Where(outbox.EventKeyEQ(packageDNSKey(packageID, current.DNSEpoch, packageDNSPublish))).ExistX(f.ctx))

	f.dns.now = firstFailure.Add(24*time.Hour + paused - time.Second)
	job = m512ClaimSwitch(t, f, newJob.ID)
	f.dns.now = f.dns.now.Add(time.Second)
	require.NoError(t, system.FinishTask(f.ctx, job, f.dns.now, controlledFailure, ""))
	terminal := f.c.PackageChange.GetX(f.ctx, change.ID)
	require.Equal(t, packagechange.StatusFAILED, terminal.Status)
	require.Equal(t, "PACKAGE_SWITCH_RETRY_DEADLINE", terminal.LastError)
	require.Equal(t, outbox.StatusFAILED, f.c.Outbox.GetX(f.ctx, job.ID).Status)
	require.Equal(t, 1, f.c.Outbox.Query().Where(outbox.EventKeyEQ(fmt.Sprintf("task-failed:%d", job.ID))).CountX(f.ctx))

	f.dns.now = current.ExpiresAt.Add(time.Minute)
	_, err = f.repo.RetryPackageSwitch(f.ctx, packageID, terminal.ID, f.admin)
	require.Equal(t, packageSwitchExpired, kerrors.Reason(err))
	m512Renew(t, f, packageID)
	stillFailed := f.c.PackageChange.GetX(f.ctx, change.ID)
	require.Equal(t, terminal.SwitchJobID, stillFailed.SwitchJobID)
	require.Equal(t, packagechange.StatusFAILED, stillFailed.Status)
	retry, err := f.repo.RetryPackageSwitch(f.ctx, packageID, terminal.ID, f.admin)
	require.NoError(t, err)
	require.Equal(t, terminal.SwitchGeneration+1, retry.SwitchGeneration)
	require.Equal(t, packagechange.StatusPUBLISHING, retry.Status)
	require.Equal(t, order.ID, retry.OrderID)
	require.Equal(t, order.SnapshotJSON, f.c.Order.GetX(f.ctx, order.ID).SnapshotJSON)
	require.Nil(t, f.c.Outbox.GetX(f.ctx, retry.SwitchJobID).FirstFailedAt)
}

// R-PKG-13/20 / U-088: deletion fences an already running generation,
// preserves the settled order and waits for both withdrawal and exact DNS.
func TestM512PostgresSwitchDeleteFencesRunningGeneration(t *testing.T) {
	f := newM506(t)
	bought, _ := m511Start(t, f, "0", "")
	p := f.c.UserPackage.GetX(f.ctx, bought.Package.Id)
	f.publish(t, p)
	oldCNAME := f.cname(t, p)
	f.dns.now = f.dns.now.Add(time.Minute)
	change := m512PrimaryChange(t, f, p.ID)
	job := m512ClaimSwitch(t, f, change.SwitchJobID)
	p = f.c.UserPackage.GetX(f.ctx, p.ID)
	before := f.counts()
	deleteRepo := NewPackageDeleteRepo(f.repo, nil)
	_, err := deleteRepo.Delete(f.ctx, biz.PackageDeleteRequest{ID: p.ID, Revision: p.Revision, Mode: biz.PackageDeleteOnly}, f.admin)
	require.NoError(t, err)
	deleted := f.c.UserPackage.GetX(f.ctx, p.ID)
	cancelled := f.c.PackageChange.GetX(f.ctx, change.ID)
	require.Equal(t, packagechange.StatusCANCELLED, cancelled.Status)
	require.True(t, cancelled.CleanupPending)
	require.Equal(t, change.SwitchGeneration+1, cancelled.SwitchGeneration)
	require.Equal(t, change.OrderID, cancelled.OrderID)
	state, err := readPackageSwitchState(cancelled)
	require.NoError(t, err)
	require.Equal(t, packageSwitchCancelCleanup, state.Phase)
	require.Positive(t, state.Withdrawal[f.nodes[0].ID])
	require.Positive(t, state.Withdrawal[f.nodes[1].ID])
	require.Equal(t, outbox.StatusCANCELLED, f.c.Outbox.GetX(f.ctx, job.ID).Status)
	require.ErrorContains(t, f.repo.ExecutePackageSwitch(f.ctx, job), "TASK_LEASE_LOST")
	require.True(t, f.c.Outbox.Query().Where(outbox.EventKeyEQ(packageDNSKey(p.ID, deleted.DNSEpoch, packageDNSCleanup))).ExistX(f.ctx))
	require.Equal(t, oldCNAME.ProviderRecordID, f.cname(t, p).ProviderRecordID)
	require.NoError(t, f.runPackageJob(t, packageDNSCleanup, p.ID, deleted.DNSEpoch))
	f.drain(t)
	require.Empty(t, f.cname(t, p).ProviderRecordID)
	require.NotContains(t, f.dns.provider.rows, oldCNAME.ProviderRecordID)
	var deferred *biz.TaskDeferred
	require.ErrorAs(t, m512SwitchStep(t, f, cancelled.SwitchJobID), &deferred)
	require.Equal(t, "PACKAGE_SWITCH_WITHDRAWAL_WAIT", deferred.Reason)
	require.True(t, f.c.PackageChange.GetX(f.ctx, change.ID).CleanupPending)
	after := f.counts()
	require.Equal(t, before.orders, after.orders)
	require.Equal(t, before.terms, after.terms)
	require.Equal(t, before.ledger, after.ledger)
}

// R-PKG-20 / U-087: newly added backup waits for current signed evidence,
// then completes without a CNAME update or cache drain.
func TestM512PostgresSwitchBackupUsesAppliedEvidenceWithoutDNS(t *testing.T) {
	f := newM506(t)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).ClearBackupLineGroupID().Exec(f.ctx))
	bought, _ := m511Start(t, f, "0", "")
	p := f.c.UserPackage.GetX(f.ctx, bought.Package.Id)
	target := m511Plan(t, f, "TEST ONLY M512 add backup", "0", f.group.Id, &f.backup.Id, 100)
	f.dns.now = f.dns.now.Add(time.Minute)
	change := m512SwitchApply(t, f, p.ID, target.Id)
	require.Equal(t, packagechange.ModeBACKUP, change.Mode)
	before := f.counts().packageDNS
	var deferred *biz.TaskDeferred
	require.ErrorAs(t, m512SwitchStep(t, f, change.SwitchJobID), &deferred)
	require.Equal(t, "PACKAGE_SWITCH_CONFIG_WAIT", deferred.Reason)

	_, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	configs := NewNodeConfigRepo(f.dns.repo.Nodes, f.dns.repo.System, private)
	agents := NewNodeAgentRepo(configs.Store, configs.System.secrets, nil)
	node := f.nodes[1]
	m509RegisterMonitorNode(t, f.ctx, configs, node)
	version := f.c.ConfigState.Query().Where(configstate.NodeIDEQ(node.ID)).OnlyX(f.ctx).RequestedGeneration
	m509StageMonitorConfig(t, f.ctx, configs, node, version, nil, p.UserID)
	require.NoError(t, configs.Result(f.ctx, node.ID, &agentpb.ConfigResultRequest{Version: version, Status: "APPLIED"}))
	hb := m302Heartbeat()
	hb.AppliedVersion = version
	hb.SupportedSchemaVersions = []uint32{configbundle.SchemaVersion, configbundle.L2SchemaVersion}
	hb.Capabilities = []string{configbundle.L2Capability}
	f.dns.now = f.dns.now.Add(packageSwitchPollDelay)
	require.NoError(t, agents.HeartbeatAgent(f.ctx, node.ID, hb))
	require.ErrorAs(t, m512SwitchStep(t, f, change.SwitchJobID), &deferred)
	require.Equal(t, "PACKAGE_SWITCH_WITHDRAWAL_WAIT", deferred.Reason)
	withdrawing := f.c.PackageChange.GetX(f.ctx, change.ID)
	state, err := readPackageSwitchState(withdrawing)
	require.NoError(t, err)
	require.Equal(t, packageSwitchWithdrawing, state.Phase)
	require.True(t, state.DrainUntil.IsZero())
	require.Empty(t, state.Withdrawal)
	f.dns.now = f.dns.now.Add(packageSwitchPollDelay)
	require.NoError(t, m512SwitchStep(t, f, change.SwitchJobID))
	require.Equal(t, packagechange.StatusCOMPLETED, f.c.PackageChange.GetX(f.ctx, change.ID).Status)
	require.Equal(t, outbox.StatusSUCCEEDED, f.c.Outbox.GetX(f.ctx, change.SwitchJobID).Status)
	require.Equal(t, before, f.counts().packageDNS)
	require.Equal(t, p.DNSEpoch, f.c.UserPackage.GetX(f.ctx, p.ID).DNSEpoch)
}
