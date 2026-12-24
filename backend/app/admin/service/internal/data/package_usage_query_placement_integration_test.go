//go:build integration

package data

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/configblob"
	"cdn-go/app/admin/service/internal/data/ent/configstate"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/esx"
	"cdn-go/pkg/l2policy"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// U-082/U-083: only actually applied visitor entries determine the current
// denominator. Configuration replacements never rewrite occurrence ownership.
func TestM509PostgresPackageMonitorAppliedVisitorEntries(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	primary, backup, replacement := f.nodes[0], f.nodes[1], f.nodes[2]
	createNode := func(label, address string, kind node.Type) *ent.Node {
		t.Helper()
		target, err := f.c.Node.Create().SetName(label).SetMainIP(address).SetAreaID(primary.AreaID).
			SetStatus(node.StatusENABLED).SetType(kind).Save(ctx)
		require.NoError(t, err)
		return target
	}
	l2 := createNode("TEST_ONLY_M509_L2", "192.0.2.41", node.TypeL1)
	wrongOwner := createNode("TEST_ONLY_M509_WRONG_OWNER", "192.0.2.42", node.TypeL1)
	f.save(t, m403Input(primary, "DEFAULT", false), m403Input(replacement, "DEFAULT", false),
		m403Input(l2, "DEFAULT", false), m403Input(wrongOwner, "DEFAULT", false))
	// R-L2-04 stops a second layer joining a line now; data saved before the rule can still hold one.
	require.NoError(t, f.c.Node.UpdateOneID(l2.ID).SetType(node.TypeL2).Exec(ctx))
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetConnectionLimit(12).SetBandwidthLimitBps(8000).Exec(ctx))
	const customer, other = uint32(2101), uint32(2102)
	pkg, otherPkg := f.open(t, customer, time.Hour), f.open(t, other, time.Hour)
	f.dns.now = f.dns.now.UTC().Truncate(time.Minute).Add(2*time.Minute + 15*time.Second)
	minute := f.dns.now.Truncate(time.Minute).Add(-time.Minute)

	_, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	configs := NewNodeConfigRepo(f.dns.repo.Nodes, f.dns.repo.System, private)
	agents := NewNodeAgentRepo(configs.Store, configs.System.secrets, nil)
	for _, target := range []*ent.Node{primary, backup, replacement, l2, wrongOwner} {
		m509RegisterMonitorNode(t, ctx, configs, target)
	}

	historical := m509HistoryDoc(t, minute, 1, strconv.FormatUint(pkg.UserID, 10), strconv.FormatUint(pkg.ID, 10), 600, 350)
	reader := m509UsageReader(func(_ context.Context, owner, id uint64, start, end time.Time, after *esx.PackageUsageCursor) (esx.PackageUsagePage, error) {
		require.Equal(t, pkg.UserID, owner)
		require.Equal(t, pkg.ID, id)
		require.Equal(t, minute, start)
		require.Equal(t, minute.Add(time.Minute), end)
		require.Nil(t, after)
		return esx.PackageUsagePage{Documents: []json.RawMessage{historical}}, nil
	})
	repo := NewPackageUsageQueryRepo(configs, reader)
	agents.StorePackageActivity = repo.StoreHeartbeatTx

	apply := func(target *ent.Node, version uint64) {
		t.Helper()
		require.NoError(t, configs.Result(ctx, target.ID, &agentpb.ConfigResultRequest{Version: version, Status: "APPLIED"}))
	}
	stage := func(target *ent.Node, version uint64, binding *ent.UserPackage, owner uint64) string {
		t.Helper()
		return m509StageMonitorConfig(t, ctx, configs, target, version, binding, owner)
	}
	send := func(target *ent.Node, version uint64, evidence *agentpb.PackageActivity) {
		t.Helper()
		hb := m302Heartbeat()
		hb.AppliedVersion, hb.PackageActivity = version, evidence
		hb.SupportedSchemaVersions = []uint32{configbundle.SchemaVersion, configbundle.L2SchemaVersion}
		hb.Capabilities = []string{configbundle.L2Capability}
		require.NoError(t, agents.HeartbeatAgent(ctx, target.ID, hb))
	}
	sample := func(pkgID, version uint64, hash string, connections, bytesOut uint64) *agentpb.PackageActivity {
		return &agentpb.PackageActivity{
			ConfigVersion: version, ConfigSha256: hash, SampledAt: timestamppb.New(f.dns.now),
			Connections:    []*agentpb.PackageConnectionSample{{UserPackageId: pkgID, Connections: &connections}},
			TrafficMinutes: []*agentpb.PackageTrafficMinute{{UserPackageId: pkgID, Minute: timestamppb.New(minute), BytesOut: &bytesOut}},
		}
	}
	read := func(ids ...uint64) *pb.AdminPackageMonitor {
		t.Helper()
		monitor, err := repo.AdminMonitor(ctx, pkg.ID)
		require.NoError(t, err)
		got := make([]uint64, 0, len(monitor.Nodes))
		for _, n := range monitor.Nodes {
			got = append(got, n.Id)
		}
		require.ElementsMatch(t, ids, got)
		return monitor
	}

	primaryHash := stage(primary, 1, pkg, pkg.UserID)
	backupHash := stage(backup, 1, pkg, pkg.UserID)
	replacementHash := stage(replacement, 1, pkg, pkg.UserID)
	l2Hash := stage(l2, 1, pkg, pkg.UserID)
	wrongHash := stage(wrongOwner, 1, pkg, otherPkg.UserID)
	for _, target := range []*ent.Node{primary, backup, l2, wrongOwner} {
		apply(target, 1)
	}
	send(l2, 1, sample(pkg.ID, 1, l2Hash, 9, 900))
	send(wrongOwner, 1, sample(pkg.ID, 1, wrongHash, 9, 900))
	send(replacement, 1, sample(pkg.ID, 1, replacementHash, 9, 900))
	send(primary, 1, sample(pkg.ID, 1, strings.Repeat("f", 64), 9, 900))
	for _, target := range []*ent.Node{l2, wrongOwner, replacement, primary} {
		_, err := f.c.NodePackageActivity.Get(ctx, target.ID)
		require.True(t, ent.IsNotFound(err), "ineligible evidence for %s", target.Name)
	}

	good := sample(pkg.ID, 1, primaryHash, 0, 600)
	good.Connections = append(good.Connections, &agentpb.PackageConnectionSample{UserPackageId: otherPkg.ID, Connections: trans.Ptr(uint64(7))})
	send(primary, 1, good)
	require.Equal(t, map[uint64]uint64{pkg.ID: 0}, f.c.NodePackageActivity.GetX(ctx, primary.ID).Connections)
	monitor := read(primary.ID, backup.ID)
	require.Nil(t, monitor.Summary.Connections)
	require.Nil(t, monitor.Summary.BandwidthBps)
	require.NotNil(t, monitor.Nodes[0].Connections)
	require.Zero(t, *monitor.Nodes[0].Connections)
	require.Equal(t, primary.MainIP, monitor.Nodes[0].Ip)
	require.Nil(t, monitor.Nodes[1].Connections, "applied unsampled node remains visible")

	send(backup, 1, sample(pkg.ID, 1, backupHash, 0, 0))
	send(primary, 1, nil) // Ordinary heartbeat preserves still-current evidence.
	monitor = read(primary.ID, backup.ID)
	require.NotNil(t, monitor.Summary.Connections)
	require.Zero(t, *monitor.Summary.Connections)
	require.NotNil(t, monitor.Summary.BandwidthBps)
	require.EqualValues(t, 80, *monitor.Summary.BandwidthBps)
	require.Equal(t, minute, monitor.Summary.BandwidthMinute.AsTime())
	require.EqualValues(t, 12, monitor.Summary.ConnectionLimit)
	require.EqualValues(t, 8000, monitor.Summary.BandwidthLimitBps)
	user, err := repo.UserMonitor(ctx, pkg.ID, customer)
	require.NoError(t, err)
	raw, err := protojson.Marshal(user)
	require.NoError(t, err)
	require.NotContains(t, string(raw), primary.MainIP)
	require.NotContains(t, string(raw), "nodes")
	_, err = repo.UserMonitor(ctx, pkg.ID, other)
	require.ErrorContains(t, err, "USER_PACKAGE_NOT_FOUND")

	f.save(t, m403Input(replacement, "DEFAULT", false), m403Input(l2, "DEFAULT", false), m403Input(wrongOwner, "DEFAULT", false))
	send(primary, 1, sample(pkg.ID, 1, primaryHash, 77, 7700))
	require.Equal(t, map[uint64]uint64{pkg.ID: 0}, f.c.NodePackageActivity.GetX(ctx, primary.ID).Connections)
	monitor = read(backup.ID)
	require.NotNil(t, monitor.Summary.BandwidthBps)
	require.Zero(t, *monitor.Summary.BandwidthBps)

	apply(replacement, 1)
	monitor = read(backup.ID, replacement.ID)
	require.Nil(t, monitor.Summary.BandwidthBps, "the newly applied replacement has no valid sample yet")
	send(replacement, 1, sample(pkg.ID, 1, replacementHash, 2, 120))
	monitor = read(backup.ID, replacement.ID)
	require.NotNil(t, monitor.Summary.Connections)
	require.EqualValues(t, 2, *monitor.Summary.Connections)

	backupNextHash := stage(backup, 2, pkg, pkg.UserID)
	apply(backup, 2)
	send(backup, 1, sample(pkg.ID, 1, backupHash, 8, 800))
	monitor = read(backup.ID, replacement.ID)
	require.Nil(t, monitor.Summary.Connections, "prior version evidence cannot fill the applied placement")
	require.Nil(t, monitor.Summary.BandwidthBps)
	send(backup, 2, sample(pkg.ID, 2, backupNextHash, 0, 0))
	monitor = read(backup.ID, replacement.ID)
	require.NotNil(t, monitor.Summary.Connections)
	require.EqualValues(t, 2, *monitor.Summary.Connections)

	stage(backup, 3, nil, 0)
	apply(backup, 3)
	stage(replacement, 2, otherPkg, otherPkg.UserID)
	apply(replacement, 2)
	monitor = read()
	require.Nil(t, monitor.Summary.Connections)
	require.Nil(t, monitor.Summary.BandwidthBps)
	require.Nil(t, monitor.Summary.BandwidthMinute)
	history, err := repo.UserHistory(ctx, &pb.GetPackageUsageHistoryRequest{
		Id: pkg.ID, StartAt: timestamppb.New(minute), EndAt: timestamppb.New(minute.Add(time.Minute)),
	}, customer)
	require.NoError(t, err)
	require.Len(t, history.Points, 1)
	require.EqualValues(t, 600, history.Points[0].BytesOut)
	require.EqualValues(t, 350, history.Points[0].BodyBytesOut)
}

func m509RegisterMonitorNode(t *testing.T, ctx context.Context, configs *NodeConfigRepo, target *ent.Node) {
	t.Helper()
	credential := bytes.Repeat([]byte{0x59}, 32)
	defer clear(credential)
	sealed, err := configs.System.secrets.Seal(biz.NodeAgentCredentialAAD(target.ID), credential)
	require.NoError(t, err)
	require.NoError(t, configs.Store.client.NodeAgent.Create().SetNodeID(target.ID).
		SetInstallationID(uuid.NewString()).SetRegistrationRequestID(uuid.NewString()).
		SetCredentialHash(agentproto.CredentialHash(credential)).SetCredentialCiphertext(sealed).
		SetSupportedSchemaVersions([]uint32{configbundle.SchemaVersion, configbundle.L2SchemaVersion}).
		SetCapabilities([]string{configbundle.L2Capability}).Exec(ctx))
}

func m509StageMonitorConfig(t *testing.T, ctx context.Context, configs *NodeConfigRepo, target *ent.Node, version uint64, binding *ent.UserPackage, owner uint64) string {
	t.Helper()
	areaID := strconv.FormatUint(target.AreaID, 10)
	bundle := configbundle.Empty(configbundle.Node{
		ID: strconv.FormatUint(target.ID, 10), Type: string(*target.Type), Name: target.Name, AreaID: areaID, IPs: []string{target.MainIP},
	}, configbundle.Keys{Day: "2026-11-12", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x59}, 32))})
	bundle.SchemaVersion = configbundle.L2SchemaVersion
	bundle.Node.L2Policy = &configbundle.L2NodePolicy{Context: l2policy.Context{AreaID: areaID, Labels: []string{}}, TrustedL1: []configbundle.L1Peer{}}
	if binding != nil {
		site := (m507PackageHTTPSiteSource{pkg: binding}).policy()
		site.UserID = strconv.FormatUint(owner, 10)
		site.DisableReasons = []string{}
		raw, err := json.Marshal(site)
		require.NoError(t, err)
		bundle.Sites = append(bundle.Sites, raw)
	}

	wire, err := configbundle.Encode(bundle)
	require.NoError(t, err)
	defer clear(wire)
	hash := configbundle.SHA256(wire)
	metadata := configbundle.Metadata{NodeID: target.ID, Version: version, Schema: bundle.SchemaVersion, SHA256: hash, Size: int64(len(wire))}
	signature, err := configbundle.Sign(configs.Signer, metadata)
	require.NoError(t, err)
	sealed, err := configs.System.secrets.Seal(biz.ConfigBlobAAD(hash), wire)
	require.NoError(t, err)
	c := configs.Store.client
	require.NoError(t, c.ConfigBlob.CreateBulk(c.ConfigBlob.Create().SetID(hash).SetSize(metadata.Size).SetContentCiphertext(sealed)).
		OnConflictColumns(configblob.FieldID).DoNothing().Exec(ctx))
	require.NoError(t, c.NodeConfigVersion.Create().SetNodeID(target.ID).SetVersion(version).SetGeneration(version).
		SetBlobSha256(hash).SetSchemaVersion(metadata.Schema).SetSignature(signature).Exec(ctx))
	state := c.ConfigState.Query().Where(configstate.NodeIDEQ(target.ID)).OnlyX(ctx)
	require.NoError(t, c.ConfigState.UpdateOneID(state.ID).SetDesiredVersion(version).SetBuiltGeneration(state.RequestedGeneration).
		SetStatus(configstate.StatusPENDING).Exec(ctx))
	download, err := configs.Download(ctx, target.ID, version)
	require.NoError(t, err)
	defer clear(download.Content)
	require.NoError(t, configbundle.Verify(configs.Signer.Public().(ed25519.PublicKey), download.Metadata, download.Content))
	return hash
}
