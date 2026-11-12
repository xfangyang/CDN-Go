//go:build integration && agent_integration

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/userpackageterm"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"

	"github.com/stretchr/testify/require"
)

const m512OldTTL = 12 * time.Minute

// R-PKG-20, R-CFG-02–05, R-DNS-05/07, U-090: drive the production outboxes
// through a controlled native DNS API and two independently registered Linux
// Agents. Keep real requests running while the same Host moves between them.
func TestM512LinuxAgentPackageSwitchContinuity(t *testing.T) {
	ctx, cancel := context.WithTimeout(appViewer.NewSystemViewerContext(t.Context()), 4*time.Minute)
	defer cancel()
	repo := m302ProjectRoot(t)
	docker := newM302Docker(t)
	clock := new(m512SwitchClock)
	client, machine := m512SwitchDatabase(t, ctx, docker, clock)
	native := m512NativeDNS(t, ctx, repo, machine)
	packages := native.repo.PackageDNS
	configs, masterPort, caPath, caPin := m512SwitchMaster(t, machine)
	old, next, gateway := m512StartSwitchAgents(t, ctx, repo, docker, machine, client, masterPort, caPath, caPin)
	originPort := m512SwitchOrigin(t)

	purchase, assigned, target, actor := m512SwitchCatalog(t, ctx, client, machine, native, old, next)
	pkg := assigned.GetPackage().GetPackage()
	host := pkg.GetCnameFqdn()
	require.NotEmpty(t, host)
	initial := client.UserPackage.GetX(ctx, pkg.GetId())
	require.Equal(t, host, initial.CnameFqdn)
	site := m512SwitchSite{
		packages: packages, now: clock.now, packageID: initial.ID, owner: initial.UserID,
		host: host, originIP: gateway, originPort: originPort,
	}
	configs.Sources = append(configs.Sources, site)
	worker := m512SwitchWorker{machine: machine, configs: configs, dns: native.repo, now: clock.now}
	// The replacement node has a genuine initial configuration with no site.
	require.NoError(t, configs.RetryPublication(ctx, old.id))
	require.NoError(t, configs.RetryPublication(ctx, next.id))
	oldVersion := worker.awaitApplied(t, ctx, client, old.id, 0)
	nextVersion := worker.awaitApplied(t, ctx, client, next.id, 0)

	worker.until(t, ctx, "initial package CNAME", func() bool {
		records, err := native.list(ctx, host, "CNAME")
		require.NoError(t, err)
		return len(records) == 1
	}, biz.PackageDNSJob, biz.DNSRecordTaskType)
	priorCNAME := native.one(t, ctx, host, "CNAME")
	require.Equal(t, []string{initial.LineFqdn}, priorCNAME.Values)
	require.EqualValues(t, m512OldTTL/time.Second, priorCNAME.TTL)
	oldA := native.one(t, ctx, initial.LineFqdn, "A")
	require.Equal(t, []string{old.ip}, oldA.Values)

	traffic := newM512SwitchTraffic(t, native, host, old, next)
	traffic.expect(t, ctx, old, http.StatusOK, oldVersion)
	traffic.expect(t, ctx, next, http.StatusNotFound, nextVersion)
	probe := traffic.start(t, ctx)

	ordersBefore := client.Order.Query().CountX(ctx)
	balanceRowsBefore := client.BalanceTxn.Query().CountX(ctx)
	changes := data.NewPackageChangeRepo(purchase, site, packages)
	quote, err := changes.Preview(ctx, actor, data.PackageChangeRequest{UserPackageID: pkg.GetId(), TargetPlanID: target})
	require.NoError(t, err)
	require.Equal(t, data.PackageChangeModePrimary, quote.Mode)
	require.Empty(t, quote.Violations)
	require.True(t, quote.Confirmation != "", "expected an authenticated quote")
	result := m512WithIdempotency(t, ctx, "TEST-ONLY-M512-change", func(ctx context.Context) (*pb.PackageChangeResult, error) {
		return changes.Apply(ctx, actor, &pb.ApplyPackageChangeRequest{
			Id: pkg.GetId(), TargetPlanId: target, Revision: quote.Revision, Confirmation: quote.Confirmation,
		})
	})
	changeID := result.GetChange().GetId()
	require.Positive(t, changeID)
	current := client.UserPackage.GetX(ctx, pkg.GetId())
	require.Equal(t, host, current.CnameFqdn)
	require.NotEqual(t, initial.LineFqdn, current.LineFqdn)
	require.True(t, current.ExpiresAt.Equal(initial.ExpiresAt))

	// Run a real switch attempt before processing any new build. It must wait
	// for the target's fresh APPLIED receipt and leave the old native object.
	ran, reason := worker.step(t, ctx, biz.PackageSwitchJob)
	require.True(t, ran)
	require.Equal(t, "PACKAGE_SWITCH_CONFIG_WAIT", reason)
	require.Equal(t, packagechange.StatusPUBLISHING, client.PackageChange.GetX(ctx, changeID).Status)
	require.Equal(t, priorCNAME, native.one(t, ctx, host, "CNAME"))
	traffic.expect(t, ctx, next, http.StatusNotFound, nextVersion)

	// The old and new Agents each download, render, reload and report through
	// TLS/HMAC. Match the persisted versions to the OpenResty response headers.
	oldDual := worker.awaitApplied(t, ctx, client, old.id, oldVersion)
	nextDual := worker.awaitApplied(t, ctx, client, next.id, nextVersion)
	traffic.expect(t, ctx, old, http.StatusOK, oldDual)
	traffic.expect(t, ctx, next, http.StatusOK, nextDual)
	require.Equal(t, priorCNAME, native.one(t, ctx, host, "CNAME"))

	var progress m512SwitchProgress
	worker.until(t, ctx, "native CNAME cutover and exact readback", func() bool {
		progress = m512ReadProgress(t, ctx, client, changeID)
		return progress.phase == "DRAINING"
	}, biz.ConfigBuildTask, biz.PackageSwitchJob, biz.DNSRecordTaskType)
	updated := native.one(t, ctx, host, "CNAME")
	require.Equal(t, priorCNAME.ID, updated.ID)
	require.Equal(t, []string{current.LineFqdn}, updated.Values)
	require.Equal(t, oldA, native.one(t, ctx, initial.LineFqdn, "A"))
	newA := native.one(t, ctx, current.LineFqdn, "A")
	require.Equal(t, []string{next.ip}, newA.Values)
	state := client.DNSRecordState.Query().Where(dnsrecordstate.FqdnEQ(host), dnsrecordstate.KindEQ(dnsrecordstate.KindPACKAGE_CNAME)).OnlyX(ctx)
	require.Equal(t, updated.ID, state.ProviderRecordID)
	require.Positive(t, state.ReadbackGeneration)
	require.Equal(t, state.DesiredGeneration, state.ReadbackGeneration)
	require.Zero(t, state.IntentGeneration)
	require.False(t, progress.readbackAt.IsZero())
	require.True(t, progress.drainUntil.Equal(progress.readbackAt.Add(m512OldTTL)))

	// Simulate a cache holding the original A until one second before the
	// proven TTL deadline. Run the worker there and verify the old route.
	clock.freeze(progress.drainUntil.Add(-time.Second))
	ran, reason = worker.step(t, ctx, biz.PackageSwitchJob)
	require.True(t, ran)
	require.Equal(t, "PACKAGE_SWITCH_DRAINING", reason)
	require.Equal(t, "DRAINING", m512ReadProgress(t, ctx, client, changeID).phase)
	traffic.expect(t, ctx, old, http.StatusOK, oldDual)
	traffic.expect(t, ctx, next, http.StatusOK, nextDual)

	clock.resumeAt(progress.drainUntil)
	worker.until(t, ctx, "withdrawal queued after drain", func() bool {
		return m512ReadProgress(t, ctx, client, changeID).phase == "WITHDRAWING"
	}, biz.PackageSwitchJob)
	traffic.expect(t, ctx, old, http.StatusOK, oldDual)
	oldWithdrawn := worker.awaitApplied(t, ctx, client, old.id, oldDual)
	traffic.expect(t, ctx, old, http.StatusNotFound, oldWithdrawn)
	worker.until(t, ctx, "completed after old Agent applied withdrawal", func() bool {
		return client.PackageChange.GetX(ctx, changeID).Status == packagechange.StatusCOMPLETED
	}, biz.ConfigBuildTask, biz.PackageSwitchJob)

	// The continuously resolved Host stays on the replacement. The shared
	// native A objects remain intact even when the old site's config is gone.
	traffic.expect(t, ctx, next, http.StatusOK, 0)
	require.Equal(t, updated, native.one(t, ctx, host, "CNAME"))
	require.Equal(t, oldA, native.one(t, ctx, initial.LineFqdn, "A"))
	require.Equal(t, newA, native.one(t, ctx, current.LineFqdn, "A"))
	probe.assertContinuity(t, old.ip, next.ip)

	completed := client.PackageChange.GetX(ctx, changeID)
	require.Equal(t, result.GetOrderId(), completed.OrderID)
	require.Equal(t, 1, client.PackageChange.Query().CountX(ctx))
	require.Equal(t, ordersBefore+1, client.Order.Query().CountX(ctx))
	require.Equal(t, balanceRowsBefore, client.BalanceTxn.Query().CountX(ctx))
	terms := client.UserPackageTerm.Query().Where(userpackageterm.UserPackageIDEQ(pkg.GetId())).AllX(ctx)
	require.Len(t, terms, 2)
	require.Equal(t, result.GetOrderId(), client.UserPackageTerm.GetX(ctx, result.GetTerm().GetId()).OrderID)
}

type m512SwitchProgress struct {
	phase      string
	readbackAt time.Time
	drainUntil time.Time
}

func m512ReadProgress(t *testing.T, ctx context.Context, client *ent.Client, id uint64) m512SwitchProgress {
	t.Helper()
	var wire struct {
		Phase      string    `json:"phase"`
		DrainUntil time.Time `json:"drainUntil"`
		DNS        struct {
			ReadbackAt time.Time `json:"readbackAt"`
		} `json:"dns"`
	}
	change := client.PackageChange.GetX(ctx, id)
	require.NoError(t, json.Unmarshal(change.SwitchStateJSON, &wire), "read switch progress")
	return m512SwitchProgress{phase: wire.Phase, readbackAt: wire.DNS.ReadbackAt, drainUntil: wire.DrainUntil}
}

func (f m512SwitchNative) one(t *testing.T, ctx context.Context, name, kind string) dnsprovider.Record {
	t.Helper()
	records, err := f.list(ctx, name, kind)
	require.NoError(t, err)
	require.Len(t, records, 1, "exact %s %s", name, kind)
	return records[0]
}
