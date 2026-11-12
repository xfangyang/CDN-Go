//go:build integration

package data

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/changeoutbox"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/configbundle"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestM508PostgresNewPackageJoinsActiveArrears(t *testing.T) {
	f := newM506(t)
	nodes := f.dns.repo.Nodes
	projection := NewArrearsProjection(nodes, f.repo)
	receivables := NewReceivableActions(nodes, f.finance, projection)
	require.NoError(t, f.c.CDNSetting.Create().SetSection("misc").SetKey("default").
		SetValueJSON(map[string]any{"arrearsStopEnabled": true}).Exec(f.ctx))
	_, err := receivables.Create(f.ctx, &pb.CreateReceivableRequest{
		UserId: uint64(m506Customer), Amount: "1", DueAt: timestamppb.New(f.dns.now.Add(-2 * time.Hour)),
	}, f.admin)
	require.NoError(t, err)
	result, err := f.purchase.Assign(f.ctx, f.admin, &pb.AdminAssignPackageRequest{
		UserId: uint64(m506Customer), PlanId: f.plan.Id, Period: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH,
	})
	require.NoError(t, err)
	require.Equal(t, pb.UserPackageStatus_USER_PACKAGE_STATUS_DISABLED, result.Package.Package.Status)
	require.Equal(t, []pb.UserPackageDisableReason{pb.UserPackageDisableReason_USER_PACKAGE_DISABLE_REASON_ARREARS},
		result.Package.Package.DisableReasons)
	require.Empty(t, f.open(t, m506Other, time.Hour).DisableReasons)
}

// R-FIN-07 / U-079: exact grace, multiple receivables, account isolation, and
// the setting switch use the durable package-to-resource config publication.
func TestM508PostgresArrearsProjectionAndSignedConfig(t *testing.T) {
	f := newM506(t)
	nodes := f.dns.repo.Nodes
	system := f.dns.repo.System
	projection := NewArrearsProjection(nodes, f.repo)
	system.Arrears = projection
	receivables := NewReceivableActions(nodes, f.finance, projection)
	primary := f.open(t, m506Customer, 72*time.Hour)
	streamPackage := f.open(t, m506Customer, 72*time.Hour)
	other := f.open(t, m506Other, 72*time.Hour)
	deleted := f.open(t, m506Customer, 72*time.Hour)
	require.NoError(t, f.c.UserPackage.UpdateOneID(primary.ID).SetDisableReasons([]string{"ADMIN", "TRAFFIC_EXHAUSTED"}).
		SetStatus(userpackage.StatusDISABLED).Exec(f.ctx))
	require.NoError(t, f.c.UserPackage.UpdateOneID(deleted.ID).SetDisableReasons([]string{"ARREARS"}).
		SetStatus(userpackage.StatusDELETED).Exec(f.ctx))

	create := func(owner uint32, due time.Time) *pb.Receivable {
		t.Helper()
		receipt, err := receivables.Create(f.ctx, &pb.CreateReceivableRequest{
			UserId: uint64(owner), Amount: "1.000001", DueAt: timestamppb.New(due), Remark: "TEST ONLY M508 debt",
		}, f.admin)
		require.NoError(t, err)
		return receipt
	}
	settle := func(receipt *pb.Receivable) {
		t.Helper()
		_, err := receivables.Settle(f.ctx, &pb.SettleReceivableRequest{
			Id: receipt.Id, SettlementNote: "TEST ONLY M508 settlement",
		}, f.admin)
		require.NoError(t, err)
	}
	requirePackage := func(pkg *ent.UserPackage, revision uint64, status userpackage.Status, reasons ...string) {
		t.Helper()
		row := f.c.UserPackage.GetX(f.ctx, pkg.ID)
		require.Equal(t, pkg.Revision+revision, row.Revision)
		require.Equal(t, status, row.Status)
		require.ElementsMatch(t, reasons, row.DisableReasons)
	}
	arrearsEvents := func() *ent.ChangeOutboxQuery {
		return f.c.ChangeOutbox.Query().Where(changeoutbox.ReasonEQ("PACKAGE_ARREARS"))
	}

	// Even an overdue receivable cannot stop a customer before the switch exists.
	overdueWhileOff := create(m506Customer, f.dns.now.Add(-3*time.Hour))
	require.NoError(t, projection.SweepArrears(f.ctx))
	requirePackage(primary, 0, userpackage.StatusDISABLED, "ADMIN", "TRAFFIC_EXHAUSTED")
	requirePackage(streamPackage, 0, userpackage.StatusACTIVE)
	require.Zero(t, arrearsEvents().CountX(f.ctx))
	setting := f.c.CDNSetting.Create().SetSection("misc").SetKey("default").
		SetValueJSON(map[string]any{"attackQpsThreshold": float64(1)}).SaveX(f.ctx)
	require.NoError(t, projection.SweepArrears(f.ctx))
	requirePackage(streamPackage, 0, userpackage.StatusACTIVE)
	require.Zero(t, arrearsEvents().CountX(f.ctx))
	settle(overdueWhileOff)
	dueAt := f.dns.now.Add(time.Minute)
	first := create(m506Customer, dueAt)
	second := create(m506Customer, dueAt)
	otherDueAt := dueAt.Add(time.Hour)
	create(m506Other, otherDueAt)

	// Use the normal setting update to commit the setting and its projection.
	updateEnabled := func(enabled bool) (*pb.SystemSetting, error) {
		t.Helper()
		current := f.c.CDNSetting.GetX(f.ctx, setting.ID)
		values, err := structpb.NewStruct(map[string]any{"arrearsStopEnabled": enabled})
		require.NoError(t, err)
		return system.UpdateSection(f.ctx, &pb.UpdateSystemSettingRequest{
			Section: "misc", Revision: current.Revision, Data: &pb.SystemSetting{Values: values},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"arrears_stop_enabled"}},
		})
	}
	setEnabled := func(enabled bool) {
		t.Helper()
		updated, err := updateEnabled(enabled)
		require.NoError(t, err)
		require.Equal(t, enabled, updated.GetValues().GetFields()["arrearsStopEnabled"].GetBoolValue())
	}
	boundary := dueAt.Add(2 * time.Hour)
	f.dns.now = boundary.Add(-time.Nanosecond)
	require.NoError(t, projection.SweepArrears(f.ctx))
	setEnabled(true)
	require.NoError(t, projection.SweepArrears(f.ctx))
	requirePackage(streamPackage, 0, userpackage.StatusACTIVE)
	require.Zero(t, arrearsEvents().CountX(f.ctx))

	f.dns.now = boundary
	require.NoError(t, projection.SweepArrears(f.ctx))
	requirePackage(primary, 1, userpackage.StatusDISABLED, "ADMIN", "TRAFFIC_EXHAUSTED", "ARREARS")
	requirePackage(streamPackage, 1, userpackage.StatusDISABLED, "ARREARS")
	requirePackage(other, 0, userpackage.StatusACTIVE)
	requirePackage(deleted, 0, userpackage.StatusDELETED, "ARREARS")
	events := arrearsEvents().Order(changeoutbox.ByID()).AllX(f.ctx)
	require.Len(t, events, 2)
	require.Equal(t, strconv.FormatUint(primary.ID, 10), events[0].ResourceID)
	require.Equal(t, strconv.FormatUint(streamPackage.ID, 10), events[1].ResourceID)
	for _, event := range events {
		require.Equal(t, "user_package", event.ResourceType)
		require.Equal(t, boundary, event.CreatedAt.UTC())
		require.ElementsMatch(t, []uint64{f.nodes[0].ID, f.nodes[1].ID}, event.NodeIds)
	}
	require.NoError(t, projection.SweepArrears(f.ctx))
	require.Equal(t, 2, arrearsEvents().CountX(f.ctx))

	public, signingKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	t.Cleanup(func() { clear(signingKey) })
	configs := NewNodeConfigRepo(nodes, system, signingKey)
	configs.Sources = append(configs.Sources, m507PackageHTTPSiteSource{repo: f.repo, pkg: streamPackage, now: nodes.Now})
	for _, node := range f.nodes {
		id := strconv.FormatUint(node.ID, 10)
		require.NoError(t, f.c.NodeAgent.Create().SetNodeID(node.ID).
			SetInstallationID("TEST-ONLY M508 installation "+id).SetRegistrationRequestID("TEST-ONLY M508 request "+id).
			SetCredentialHash("TEST-ONLY M508 hash").SetCredentialCiphertext("TEST-ONLY M508 ciphertext").
			SetSupportedSchemaVersions([]uint32{configbundle.SchemaVersion, configbundle.L2SchemaVersion}).
			SetCapabilities([]string{configbundle.L2Capability}).Exec(f.ctx))
	}
	assertSigned := func(disabled bool, siteReasons ...string) {
		t.Helper()
		bundle := m508ArrearsSignedBundle(t, f, configs, public, f.nodes[0].ID)
		require.Len(t, bundle.Sites, 1)
		require.Empty(t, bundle.Streams) // M6 supplies the production Stream policy source.
		site, err := configbundle.ParseV2Site(bundle.Sites[0])
		require.NoError(t, err)
		require.ElementsMatch(t, siteReasons, site.DisableReasons)
		placed, streamReasons, err := UserPackageConfig(f.ctx, f.c, f.nodes[0].ID, streamPackage.ID, uint32(streamPackage.UserID), nil, nodes.Now())
		require.NoError(t, err)
		require.True(t, placed)
		require.Equal(t, disabled, len(streamReasons) != 0)
	}
	assertSigned(true, "USER", "ARREARS")
	settle(first)
	requirePackage(streamPackage, 1, userpackage.StatusDISABLED, "ARREARS")
	require.Equal(t, 2, arrearsEvents().CountX(f.ctx), "another overdue receivable still applies")

	setEnabled(false)
	requirePackage(primary, 2, userpackage.StatusDISABLED, "ADMIN", "TRAFFIC_EXHAUSTED")
	requirePackage(streamPackage, 2, userpackage.StatusACTIVE)
	requirePackage(deleted, 0, userpackage.StatusDELETED, "ARREARS")
	require.Equal(t, 4, arrearsEvents().CountX(f.ctx))
	assertSigned(false, "USER")
	require.NoError(t, projection.SweepArrears(f.ctx))
	require.Equal(t, 4, arrearsEvents().CountX(f.ctx))

	setEnabled(true)
	requirePackage(primary, 3, userpackage.StatusDISABLED, "ADMIN", "TRAFFIC_EXHAUSTED", "ARREARS")
	requirePackage(streamPackage, 3, userpackage.StatusDISABLED, "ARREARS")
	require.Equal(t, 6, arrearsEvents().CountX(f.ctx), "reopening uses the original overdue date")

	f.dns.now = otherDueAt.Add(2 * time.Hour)
	settle(second)
	requirePackage(primary, 4, userpackage.StatusDISABLED, "ADMIN", "TRAFFIC_EXHAUSTED")
	requirePackage(streamPackage, 4, userpackage.StatusACTIVE)
	requirePackage(other, 0, userpackage.StatusACTIVE)
	require.Equal(t, 8, arrearsEvents().CountX(f.ctx), "settlement only rechecks the affected user")
	require.NoError(t, projection.SweepArrears(f.ctx))
	requirePackage(other, 1, userpackage.StatusDISABLED, "ARREARS")
	require.Equal(t, 9, arrearsEvents().CountX(f.ctx))
	require.Equal(t, 4, f.c.Receivable.Query().CountX(f.ctx))
	require.Zero(t, f.c.Order.Query().CountX(f.ctx))
	require.Zero(t, f.c.BalanceTxn.Query().CountX(f.ctx))

	license, unusedSigner := m206Runtime(t, system.CustomerRepo)
	clear(unusedSigner)
	nodes.License = license
	_, err = updateEnabled(false)
	require.True(t, biz.IsLicenseReadOnly(err), "%v", err)
	err = projection.SweepArrears(f.ctx)
	require.True(t, biz.IsLicenseReadOnly(err), "%v", err)
	require.Equal(t, true, f.c.CDNSetting.GetX(f.ctx, setting.ID).ValueJSON["arrearsStopEnabled"])
	requirePackage(other, 1, userpackage.StatusDISABLED, "ARREARS")
	require.Equal(t, 9, arrearsEvents().CountX(f.ctx))
}

func m508ArrearsSignedBundle(t *testing.T, f *m506Fixture, configs *NodeConfigRepo, public ed25519.PublicKey, nodeID uint64) configbundle.Bundle {
	t.Helper()
	state, err := configStateRow(f.ctx, f.c, nodeID, false)
	require.NoError(t, err)
	requested := state.RequestedGeneration
	require.Greater(t, requested, state.BuiltGeneration)
	f.dns.now = f.dns.now.Add(2 * time.Second)
	unmerged := f.c.ChangeOutbox.Query().Where(changeoutbox.MergedAtIsNil())
	for remaining := unmerged.CountX(f.ctx); remaining != 0; remaining = unmerged.CountX(f.ctx) {
		require.NoError(t, configs.Merge(f.ctx))
		require.Less(t, unmerged.CountX(f.ctx), remaining)
	}
	for {
		job, err := configs.System.ClaimTask(f.ctx, f.dns.now, []string{biz.ConfigBuildTask})
		require.NoError(t, err)
		require.NotNil(t, job, "expected config task for generation %d", requested)
		raw, err := configs.System.LoadTaskPayload(f.ctx, job)
		require.NoError(t, err)
		var input biz.ConfigBuildInput
		err = json.Unmarshal(raw, &input)
		clear(raw)
		require.NoError(t, err)
		builtFor, err := configs.Build(f.ctx, job, input)
		require.NoError(t, err)
		require.Equal(t, input.NodeID, builtFor)
		require.NoError(t, configs.System.FinishTask(f.ctx, job, f.dns.now, nil, ""))
		if input.NodeID == nodeID && input.Generation == requested {
			break
		}
	}
	version, err := configs.DesiredVersion(f.ctx, nodeID)
	require.NoError(t, err)
	file, err := configs.Download(f.ctx, nodeID, version)
	require.NoError(t, err)
	defer clear(file.Content)
	require.NoError(t, configbundle.Verify(public, file.Metadata, file.Content))
	bundle, err := configbundle.Decode(file.Content)
	require.NoError(t, err)
	return bundle
}
