//go:build integration && m405_review

package data

import (
	"bytes"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/linegroup"
	"cdn-go/app/admin/service/internal/data/ent/monitorgroup"
	"cdn-go/app/admin/service/internal/data/ent/monitorpoint"
	"cdn-go/app/admin/service/internal/data/ent/monitorpolicy"
	"cdn-go/app/admin/service/internal/data/ent/monitortarget"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeip"
	"cdn-go/app/admin/service/internal/data/ent/rootdomain"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/monitorproto"
	"context"
	"database/sql"
	"encoding/json"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type m405UIConfig struct {
	DSN     string `json:"dsn"`
	KeyFile string `json:"keyFile"`
	RunID   string `json:"runId"`
}
type m405UITransport struct{}

func (m405UITransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != "api.cloudflare.com" {
		return nil, biz.DNSError("TARGET_CHANGED")
	}
	copy := req.Clone(req.Context())
	u := *req.URL
	u.Scheme = "http"
	u.Host = "127.0.0.1:7836"
	copy.URL = &u
	copy.Host = u.Host
	return http.DefaultTransport.RoundTrip(copy)
}

type m405UIReferences struct{ groupID, rootID uint64 }

func (s m405UIReferences) Roots(_ context.Context, _ *ent.Client, id uint64) ([]uint64, error) {
	if id == s.groupID {
		return []uint64{s.rootID}, nil
	}
	return nil, nil
}
func (s m405UIReferences) DeletionUsed(_ context.Context, _ *ent.Client, id uint64) (bool, error) {
	return id == s.groupID, nil
}
func (r m405UIReferences) PublishingRoots(ctx context.Context, c *ent.Client, lineID uint64) ([]uint64, error) {
	return r.Roots(ctx, c, lineID)
}
func (m405UIReferences) KnownTables() []string { return nil }

// Fresh M405 inventory only. Actual DNS effects go through the native Cloudflare adapter at the owned loopback fixture.
func TestM405SeedBrowserMonitor(t *testing.T) {
	raw, e := os.ReadFile(os.Getenv("CDN_M405_UI_DEPENDENCIES"))
	require.NoError(t, e)
	var config m405UIConfig
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/cdn_go_m405_ui", u.Path)
	require.NotEmpty(t, config.RunID)
	keys, e := crypto.LoadKeyringFile(config.KeyFile)
	require.NoError(t, e)
	db, e := sql.Open("pgx", config.DSN)
	require.NoError(t, e)
	defer db.Close()
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	ctx := appViewer.NewSystemViewerContext(t.Context())
	nodes := NewNodeRepo(c, "postgres", nil)
	system := NewSystemRepo(&CustomerRepo{client: c, driver: "postgres", secrets: keys, Now: nodes.Now})
	dns := NewDNSRepo(nodes, system, keys)
	dns.BuildProvider = func(cfg dnsprovider.Config) (dnsprovider.Provider, error) {
		require.Equal(t, "cloudflare", cfg.Provider)
		require.True(t, strings.HasPrefix(cfg.Credentials["api_token"], "FAKE_M405_"))
		cfg.HTTPClient = &http.Client{Transport: m405UITransport{}}
		return dnsprovider.New(cfg)
	}
	lines := NewLineGroupRepo(dns)
	refs := &DNSNodeReferences{DNS: dns, Lines: lines}
	nodes.References = []NodeReferenceChecks{refs}
	dns.References = []DNSReferenceChecks{lines}
	dns.LineGuard = lines.GuardTask
	monitor := NewMonitorRepo(nodes, system, lines)
	refs.Monitors = monitor
	lines.Monitors = monitor
	lines.MonitorAvailability = monitor.RouteAvailable
	dns.MonitorGuard = monitor.GuardDNS
	dns.MonitorReadback = monitor.ConfirmDNSReadback
	require.Positive(t, c.User.Query().CountX(ctx), "fresh authenticated preparation must precede this one-time seed")
	require.Zero(t, c.Node.Query().CountX(ctx))
	require.Zero(t, c.DNSAccount.Query().CountX(ctx))
	require.Zero(t, c.MonitorPoint.Query().CountX(ctx))
	require.NotEmpty(t, os.Getenv("CDN_M405_UI_DATA"))
	probeIP := "192.168.0.50"
	if value := os.Getenv("CDN_M405_PROBE_ADDRESS"); value != "" {
		probeIP = value
	}
	area, e := c.Area.Create().SetName("FAKE_M405_LOCAL_FIXTURE").Save(ctx)
	require.NoError(t, e)
	main, e := c.Node.Create().SetName("FAKE_M405_MAIN_LOCAL").SetAreaID(area.ID).SetMainIP(probeIP).SetStatus(node.StatusENABLED).SetType(node.TypeL1).SetBandwidthLimitBps(10000000).Save(ctx)
	require.NoError(t, e)
	backup, e := c.Node.Create().SetName("FAKE_M405_BACKUP_LOCAL").SetAreaID(area.ID).SetMainIP("192.168.1.102").SetStatus(node.StatusENABLED).SetType(node.TypeL1).Save(ctx)
	require.NoError(t, e)
	crud, e := c.Node.Create().SetName("FAKE_M405_CRUD_NO_DNS").SetAreaID(area.ID).SetMainIP("192.0.2.201").SetStatus(node.StatusENABLED).SetType(node.TypeL1).Save(ctx)
	require.NoError(t, e)
	ip, e := c.NodeIP.Create().SetNodeID(main.ID).SetIP("192.0.2.202").Save(ctx)
	require.NoError(t, e)
	credentials := bytes.Repeat([]byte{71}, 32)
	defer clear(credentials)
	sealed, e := keys.Seal(biz.NodeAgentCredentialAAD(main.ID), credentials)
	require.NoError(t, e)
	_, e = c.NodeAgent.Create().SetNodeID(main.ID).SetInstallationID(uuid.NewString()).SetRegistrationRequestID(uuid.NewString()).SetCredentialHash(monitorproto.CredentialHash(credentials)).SetCredentialCiphertext(sealed).SetAgentVersion("1.0.0-test-only").SetOpenrestyVersion("1.29.9.1").SetCapabilities([]string{"config-v1"}).SetSupportedSchemaVersions([]uint32{1}).SetReportedIps([]string{probeIP}).SetOs("test-only").SetArch("amd64").Save(ctx)
	require.NoError(t, e)
	credJSON, _ := json.Marshal(biz.DNSCredentials{Credentials: map[string]string{"api_token": "FAKE_M405_BROWSER_TOKEN_0001"}})
	account, e := dns.CreateAccount(ctx, &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{Name: trans.Ptr("FAKE_M405_ACCOUNT"), Provider: trans.Ptr("cloudflare"), CredentialsJson: trans.Ptr(string(credJSON)), Ttl: trans.Ptr(uint32(600))}})
	require.NoError(t, e)
	root, e := dns.CreateRoot(ctx, &pb.CreateRootDomainRequest{Data: &pb.RootDomain{Domain: trans.Ptr("example.test"), DnsAccountId: trans.Ptr(account.Id)}})
	require.NoError(t, e)
	line, e := lines.Create(ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{Name: trans.Ptr("FAKE_M405_NATIVE_DNS_LINE"), AreaId: trans.Ptr(area.ID), ResolveLabel: trans.Ptr("m405-local")}})
	require.NoError(t, e)
	lines.References = m405UIReferences{groupID: line.Id, rootID: root.Id}
	_, e = lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{Id: line.Id, Revision: line.Revision, Members: []*pb.LineMemberInput{{NodeId: main.ID, DnsLine: "DEFAULT", Role: trans.Ptr(pb.LineMemberRole_LINE_MEMBER_ROLE_PRIMARY)}, {NodeId: backup.ID, DnsLine: "DEFAULT", Role: trans.Ptr(pb.LineMemberRole_LINE_MEMBER_ROLE_BACKUP)}}})
	require.NoError(t, e)
	for {
		job, e := system.ClaimTask(ctx, nodes.Now(), []string{biz.DNSRecordTaskType})
		require.NoError(t, e)
		if job == nil {
			break
		}
		runErr := dns.Execute(ctx, job)
		require.NoError(t, runErr)
		require.NoError(t, system.FinishTask(ctx, job, nodes.Now(), runErr, ""))
	}
	states, e := c.DNSRecordState.Query().All(ctx)
	require.NoError(t, e)
	require.NotEmpty(t, states)
	for _, state := range states {
		require.Equal(t, state.DesiredGeneration, state.ReadbackGeneration)
		require.NotEmpty(t, state.ProviderRecordID)
	}
	group, e := monitor.CreateGroup(ctx, &pb.CreateMonitorGroupRequest{Data: &pb.MonitorGroup{Name: trans.Ptr("FAKE_M405_TWO_REAL_DAEMONS"), MinimumValidPoints: trans.Ptr(uint32(2)), FailureRatio: trans.Ptr(0.5)}})
	require.NoError(t, e)
	pointIDs := []string{}
	for i := 1; i <= 3; i++ {
		groups := []uint64{}
		if i <= 2 {
			groups = []uint64{group.Id}
		}
		point, e := monitor.CreatePoint(ctx, &pb.CreateMonitorPointRequest{Data: &pb.MonitorPoint{Name: trans.Ptr("FAKE_M405_POINT_" + strconv.Itoa(i)), Enabled: trans.Ptr(true), GroupIds: groups, HeartbeatIntervalSeconds: trans.Ptr(uint32(2)), PollIntervalSeconds: trans.Ptr(uint32(1)), RequestTimeoutMs: trans.Ptr(uint32(3000)), Concurrency: trans.Ptr(uint32(4))}})
		require.NoError(t, e)
		pointIDs = append(pointIDs, strconv.FormatUint(point.Id, 10))
	}
	policy, e := monitor.CreatePolicy(ctx, &pb.CreateMonitorPolicyRequest{Data: &pb.MonitorPolicy{Name: trans.Ptr("FAKE_M405_HTTP_REAL_PROBE"), Scope: trans.Ptr("IP"), NodeId: trans.Ptr(main.ID), NodeIpId: trans.Ptr(uint64(0)), Enabled: trans.Ptr(true), Protocol: trans.Ptr("HTTP"), Port: trans.Ptr(uint32(7841)), Path: trans.Ptr("/ready"), Host: trans.Ptr("m405-probe.test"), ExpectedStatus: trans.Ptr(uint32(200)), TimeoutMs: trans.Ptr(uint32(1000)), IntervalSeconds: trans.Ptr(uint32(5)), ConsecutiveThreshold: trans.Ptr(uint32(2)), Action: trans.Ptr("PAUSE"), GroupIds: []uint64{group.Id}}})
	require.NoError(t, e)
	require.NoError(t, monitor.Sweep(ctx))
	require.NoError(t, monitor.Sweep(ctx))
	targets, e := monitor.ListTargets(ctx, &paging.PagingRequest{})
	require.NoError(t, e)
	require.Len(t, targets.Items, 1)
	target := targets.Items[0]
	m405ExportBrowserSeed(t, config, main, backup, crud, ip, pointIDs, group.Id, policy.Id, root.Id, line.Id, target, credentials)
}

func m405ExportBrowserSeed(t *testing.T, config m405UIConfig, main, backup, crud *ent.Node, ip *ent.NodeIP, pointIDs []string, groupID, policyID, rootID, lineID uint64, target *pb.MonitorTarget, credentials []byte) {
	t.Helper()
	var raw []byte
	var e error
	id := func(v uint64) string { return strconv.FormatUint(v, 10) }
	outDir := filepath.Dir(os.Getenv("CDN_M405_UI_DATA"))
	referencesFile := filepath.Join(outDir, "ui", "references.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(referencesFile), 0700))
	binding := map[string]any{"runId": config.RunID, "lineGroupId": id(lineID), "rootDomainId": id(rootID)}
	raw, e = json.MarshalIndent(binding, "", "  ")
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(referencesFile, append(raw, '\n'), 0600))
	privateFile := filepath.Join(outDir, "ui", "node-agent-private.json")
	private := map[string]any{"runId": config.RunID, "nodeId": id(main.ID), "credential": credentials}
	raw, e = json.Marshal(private)
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(privateFile, raw, 0600))
	clear(raw)
	public := map[string]any{"runId": config.RunID, "nodeId": id(main.ID), "nodeName": main.Name, "nodeIpId": id(ip.ID), "crudNodeId": id(crud.ID), "backupNodeId": id(backup.ID), "areaId": id(main.AreaID), "pointIds": pointIDs[:2], "unregisteredPointId": pointIDs[2], "groupIds": []string{id(groupID)}, "policyIds": []string{id(policyID)}, "targetIds": []string{id(target.Id)}, "rootDomainId": id(rootID), "lineGroupId": id(lineID), "probeAddress": main.MainIP, "referencesFile": referencesFile, "targetExpectations": []map[string]any{{"id": id(target.Id), "state": target.State, "desiredPaused": target.DesiredPaused, "appliedPaused": target.AppliedPaused, "pending": target.Pending, "pauseReasons": target.PauseReasons}}}
	raw, e = json.MarshalIndent(public, "", "  ")
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(os.Getenv("CDN_M405_UI_DATA"), append(raw, '\n'), 0600))
}

// Completes only the export after the first run reached its final read-only list call.
// It cannot re-create inventory, enqueue work, run migrations or repeat a native DNS write.
func TestM405CompleteBrowserSeedExport(t *testing.T) {
	raw, e := os.ReadFile(os.Getenv("CDN_M405_UI_DEPENDENCIES"))
	require.NoError(t, e)
	var config m405UIConfig
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/cdn_go_m405_ui", u.Path)
	require.NotEmpty(t, config.RunID)
	db, e := sql.Open("pgx", config.DSN)
	require.NoError(t, e)
	defer db.Close()
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	ctx := appViewer.NewSystemViewerContext(t.Context())
	require.Equal(t, 3, c.Node.Query().CountX(ctx))
	require.Equal(t, 3, c.MonitorPoint.Query().CountX(ctx))
	require.Equal(t, 1, c.DNSAccount.Query().CountX(ctx))
	require.Equal(t, 1, c.MonitorPolicy.Query().CountX(ctx))
	require.Zero(t, c.MonitorResult.Query().CountX(ctx))
	main := c.Node.Query().Where(node.NameEQ("FAKE_M405_MAIN_LOCAL")).OnlyX(ctx)
	backup := c.Node.Query().Where(node.NameEQ("FAKE_M405_BACKUP_LOCAL")).OnlyX(ctx)
	crud := c.Node.Query().Where(node.NameEQ("FAKE_M405_CRUD_NO_DNS")).OnlyX(ctx)
	ip := c.NodeIP.Query().Where(nodeip.NodeIDEQ(main.ID), nodeip.IPEQ("192.0.2.202")).OnlyX(ctx)
	points := c.MonitorPoint.Query().Where(monitorpoint.NameHasPrefix("FAKE_M405_POINT_")).Order(monitorpoint.ByID()).AllX(ctx)
	require.Len(t, points, 3)
	pointIDs := []string{}
	for _, p := range points {
		require.Nil(t, p.CredentialHash)
		pointIDs = append(pointIDs, strconv.FormatUint(p.ID, 10))
	}
	group := c.MonitorGroup.Query().Where(monitorgroup.NameEQ("FAKE_M405_TWO_REAL_DAEMONS")).OnlyX(ctx)
	policy := c.MonitorPolicy.Query().Where(monitorpolicy.NameEQ("FAKE_M405_HTTP_REAL_PROBE")).OnlyX(ctx)
	root := c.RootDomain.Query().Where(rootdomain.DomainEQ("example.test")).OnlyX(ctx)
	line := c.LineGroup.Query().Where(linegroup.NameEQ("FAKE_M405_NATIVE_DNS_LINE")).OnlyX(ctx)
	states := c.DNSRecordState.Query().AllX(ctx)
	require.Len(t, states, 1)
	require.Equal(t, states[0].DesiredGeneration, states[0].ReadbackGeneration)
	require.NotEmpty(t, states[0].ProviderRecordID)
	setting := c.MonitorSetting.GetX(ctx, 1)
	require.Nil(t, setting.DNSAutoSwitchEnabled)
	target := c.MonitorTarget.Query().Where(monitortarget.NodeIDEQ(main.ID), monitortarget.NodeIPIDEQ(0)).OnlyX(ctx)
	keys, e := crypto.LoadKeyringFile(config.KeyFile)
	require.NoError(t, e)
	nodes := NewNodeRepo(c, "postgres", nil)
	system := NewSystemRepo(&CustomerRepo{client: c, driver: "postgres", secrets: keys, Now: nodes.Now})
	monitor := NewMonitorRepo(nodes, system, nil)
	dto, e := monitor.GetTarget(ctx, target.ID)
	require.NoError(t, e)
	agent := c.NodeAgent.Query().OnlyX(ctx)
	credentials, e := keys.Open(biz.NodeAgentCredentialAAD(main.ID), agent.CredentialCiphertext)
	require.NoError(t, e)
	defer clear(credentials)
	require.True(t, bytes.Equal(credentials, bytes.Repeat([]byte{71}, 32)))
	m405ExportBrowserSeed(t, config, main, backup, crud, ip, pointIDs, group.ID, policy.ID, root.ID, line.ID, dto, credentials)
}
