package data

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/l2condition"
	"cdn-go/app/admin/service/internal/data/ent/l2member"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/l2policy"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
)

type m406Fixture struct {
	ctx             context.Context
	c               *ent.Client
	nodes           *NodeRepo
	repo            *L2Repo
	areas           *AreaRepo
	local, overseas *pb.Area
	l1, l2, other   *ent.Node
	config          *pb.L2Config
	builtin         *ent.L2Condition
}

func newM406(t *testing.T, c *ent.Client, driver string) *m406Fixture {
	t.Helper()
	ctx := enttest.NewSystemViewerCtx(t.Context())
	nodes := NewNodeRepo(c, driver, nil)
	f := &m406Fixture{ctx: ctx, c: c, nodes: nodes, repo: NewL2Repo(nodes), areas: NewAreaRepo(nodes)}
	var e error
	f.local, e = f.areas.Create(ctx, &pb.CreateAreaRequest{Data: &pb.Area{Name: trans.Ptr("FAKE_M406 mainland")}})
	require.NoError(t, e)
	require.False(t, f.local.GetIsOverseas())
	f.overseas, e = f.areas.Create(ctx, &pb.CreateAreaRequest{Data: &pb.Area{Name: trans.Ptr("FAKE_M406 overseas"), IsOverseas: trans.Ptr(true), L2ProbePort: trans.Ptr(uint32(8081))}})
	require.NoError(t, e)
	largeCount, e := c.Node.Query().Where(node.IDGTE(9007199254740993)).Count(ctx)
	require.NoError(t, e)
	f.l1, e = c.Node.Create().SetID(9007199254740993 + uint64(largeCount)*4).SetName("FAKE_M406 L1").SetAreaID(f.overseas.Id).SetMainIP("192.0.2.11").SetType(node.TypeL1).SetStatus(node.StatusENABLED).SetLabels([]string{"Overseas"}).Save(ctx)
	require.NoError(t, e)
	f.l2, e = c.Node.Create().SetName("FAKE_M406 L2").SetAreaID(f.local.Id).SetMainIP("192.0.2.21").SetType(node.TypeL2).SetStatus(node.StatusENABLED).Save(ctx)
	require.NoError(t, e)
	f.other, e = c.Node.Create().SetName("FAKE_M406 L2 other").SetAreaID(f.overseas.Id).SetMainIP("192.0.2.31").SetType(node.TypeL2).SetStatus(node.StatusENABLED).Save(ctx)
	require.NoError(t, e)
	require.NoError(t, f.repo.EnsureBuiltin(ctx))
	require.NoError(t, f.repo.EnsureBuiltin(ctx))
	f.builtin, e = c.L2Condition.Query().Where(l2condition.BuiltinEQ(true)).Only(ctx)
	require.NoError(t, e)
	f.config, e = f.repo.CreateConfig(ctx, &pb.CreateL2ConfigRequest{Data: &pb.L2Config{Name: trans.Ptr("FAKE_M406 pool"), AreaId: trans.Ptr(f.local.Id), Mode: trans.Ptr(pb.L2Mode_L2_MODE_CACHE_ONLY), LoadMethod: trans.Ptr(pb.L2LoadMethod_L2_LOAD_METHOD_URL_HASH)}})
	require.NoError(t, e)
	return f
}
func (f *m406Fixture) save(t *testing.T, members ...*pb.L2MemberInput) *pb.L2Configuration {
	t.Helper()
	current, e := f.repo.GetConfig(f.ctx, f.config.Id)
	require.NoError(t, e)
	result, e := f.repo.SaveMembers(f.ctx, &pb.SaveL2MembersRequest{Id: current.Id, Revision: current.Revision, Members: members})
	require.NoError(t, e)
	f.config = result.Config
	return result
}
func (f *m406Fixture) snapshot(t *testing.T, n *ent.Node) configbundle.Bundle {
	t.Helper()
	fresh, e := f.c.Node.Get(f.ctx, n.ID)
	require.NoError(t, e)
	b := configbundle.Empty(configbundle.Node{ID: strconv.FormatUint(fresh.ID, 10), Type: string(*fresh.Type), AreaID: strconv.FormatUint(fresh.AreaID, 10), IPs: []string{fresh.MainIP}}, configbundle.Keys{Day: "2026-11-03", Current: base64.RawURLEncoding.EncodeToString(make([]byte, 32))})
	caps, e := (L2SnapshotSource{}).Snapshot(f.ctx, f.c, &b)
	require.NoError(t, e)
	require.Equal(t, []string{configbundle.L2Capability}, caps)
	_, e = configbundle.Encode(b)
	require.NoError(t, e)
	return b
}

func TestM406U065CRUDReferencesAndRevisions(t *testing.T) {
	runM406CRUD(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM406CRUD(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	f := newM406(t, c, driver)
	_, e := f.repo.CreateConfig(f.ctx, &pb.CreateL2ConfigRequest{Data: &pb.L2Config{Name: trans.Ptr("FAKE_M406 missingarea"), AreaId: trans.Ptr(uint64(999)), Mode: trans.Ptr(pb.L2Mode_L2_MODE_GLOBAL), LoadMethod: trans.Ptr(pb.L2LoadMethod_L2_LOAD_METHOD_ROUND_ROBIN)}})
	require.Error(t, e)
	_, e = f.repo.UpdateCondition(f.ctx, &pb.UpdateL2ConditionRequest{Id: f.builtin.ID, Revision: f.builtin.Revision, Data: &pb.L2Condition{Name: trans.Ptr("not allowed")}, UpdateMask: m301Mask("name")})
	require.ErrorContains(t, e, "BUILTIN_READ_ONLY")
	require.ErrorContains(t, f.repo.DeleteCondition(f.ctx, f.builtin.ID, f.builtin.Revision), "BUILTIN_READ_ONLY")
	areaOnly, e := f.areas.Create(f.ctx, &pb.CreateAreaRequest{Data: &pb.Area{Name: trans.Ptr("FAKE_M406 expressionarea")}})
	require.NoError(t, e)
	raw := `{"version":1,"match":{"area_id":{"eq":"` + strconv.FormatUint(areaOnly.Id, 10) + `"}}}`
	condition, e := f.repo.CreateCondition(f.ctx, &pb.CreateL2ConditionRequest{Data: &pb.L2Condition{Name: trans.Ptr("FAKE_M406 custom"), ExpressionJson: &raw}})
	require.NoError(t, e)
	require.ErrorContains(t, f.areas.Delete(f.ctx, areaOnly.Id), "AREA_IN_USE")
	_, e = f.repo.CreateCondition(f.ctx, &pb.CreateL2ConditionRequest{Data: &pb.L2Condition{Name: trans.Ptr("FAKE_M406 badarea"), ExpressionJson: trans.Ptr(`{"version":1,"match":{"area_id":{"eq":"9223372036854775807"}}}`)}})
	require.Error(t, e)
	for _, input := range []*pb.L2MemberInput{{NodeId: f.l1.ID}, {NodeId: 999}, {NodeId: f.l2.ID, ConditionId: 999}, {NodeId: f.l2.ID, Weight: trans.Ptr(uint32(0))}} {
		_, e = f.repo.SaveMembers(f.ctx, &pb.SaveL2MembersRequest{Id: f.config.Id, Revision: f.config.Revision, Members: []*pb.L2MemberInput{input}})
		require.Error(t, e)
	}
	got := f.save(t, &pb.L2MemberInput{NodeId: f.l2.ID}, &pb.L2MemberInput{NodeId: f.l2.ID, ConditionId: condition.Id})
	require.Len(t, got.Members, 2)
	require.Equal(t, uint32(1), got.Members[0].Configuration.GetWeight())
	_, e = f.repo.SaveMembers(f.ctx, &pb.SaveL2MembersRequest{Id: f.config.Id, Revision: f.config.Revision - 1})
	require.ErrorContains(t, e, "CONFLICT_REVISION")
	_, e = f.repo.SaveMembers(f.ctx, &pb.SaveL2MembersRequest{Id: f.config.Id, Revision: f.config.Revision, Members: []*pb.L2MemberInput{{NodeId: f.l2.ID}, {NodeId: f.l2.ID, ConditionId: condition.Id, Weight: trans.Ptr(uint32(2))}}})
	require.ErrorContains(t, e, "WEIGHT_CONFLICT")
	require.ErrorContains(t, f.repo.DeleteCondition(f.ctx, condition.Id, condition.Revision), "IN_USE")
	_, e = f.nodes.Update(f.ctx, &pb.UpdateNodeRequest{Id: f.l2.ID, Revision: f.l2.Revision, Data: &pb.Node{Type: trans.Ptr(pb.NodeType_NODE_TYPE_L1)}, UpdateMask: m301Mask("type")})
	require.ErrorContains(t, e, "NODE_IN_USE")
	lifecycle := NewNodeLifecycleRepo(f.nodes, nil, nil, nil)
	_, e = lifecycle.Start(f.ctx, biz.NodeLifecycleInput{NodeID: f.l2.ID, Revision: f.l2.Revision, Action: biz.NodeDelete})
	require.ErrorContains(t, e, "NODE_IN_USE")
	require.Zero(t, c.NodeLifecycleOperation.Query().CountX(f.ctx))
	// A line in another area can select this pool; no implicit same-area restriction. / U-065。
	lines := NewLineGroupRepo(&DNSRepo{Nodes: f.nodes})
	group, e := lines.Create(f.ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{Name: trans.Ptr("FAKE_M406 crossarea line"), AreaId: trans.Ptr(f.overseas.Id), L2ConfigId: trans.Ptr(f.config.Id)}})
	require.NoError(t, e)
	require.Equal(t, f.config.Id, group.GetL2ConfigId())
	require.ErrorContains(t, f.repo.DeleteConfig(f.ctx, f.config.Id, f.config.Revision), "IN_USE")
	// Own members may be deleted only by the explicit config deletion, never by deleting a condition/node.
	group, e = lines.Update(f.ctx, &pb.UpdateLineGroupRequest{Id: group.Id, Revision: group.Revision, Data: &pb.LineGroup{L2ConfigId: trans.Ptr(uint64(0))}, UpdateMask: m301Mask("l2ConfigId")})
	require.NoError(t, e)
	require.NoError(t, f.repo.DeleteConfig(f.ctx, f.config.Id, f.config.Revision))
	require.Zero(t, c.L2Member.Query().Where(l2member.L2ConfigIDEQ(f.config.Id)).CountX(f.ctx))
	require.Equal(t, uint64(0), c.LineGroup.GetX(f.ctx, group.Id).L2ConfigID, "explicit config deletion keeps the unrelated line")
	require.NoError(t, f.repo.DeleteCondition(f.ctx, condition.Id, condition.Revision))
	require.NoError(t, f.areas.Delete(f.ctx, areaOnly.Id))
}

func TestM406FutureSiteReferencesFailClosed(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := newM406(t, c, "sqlite3")
	_, e := c.ExecContext(f.ctx, "CREATE TABLE cdn_site_m406_unknown(id integer)")
	require.NoError(t, e)
	_, e = c.ExecContext(f.ctx, "INSERT INTO cdn_site_m406_unknown VALUES (1)")
	require.NoError(t, e)
	require.ErrorContains(t, f.repo.DeleteConfig(f.ctx, f.config.Id, f.config.Revision), "REFERENCE_UNAVAILABLE")
	require.NotNil(t, c.L2Config.GetX(f.ctx, f.config.Id))
}

func TestM406U065SnapshotInventoryAndConditionalPool(t *testing.T) {
	runM406Snapshot(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM406Snapshot(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	f := newM406(t, c, driver)
	additional, e := c.NodeIP.Create().SetNodeID(f.l2.ID).SetIP("192.0.2.22").Save(f.ctx)
	require.NoError(t, e)
	_, e = c.NodeIP.Create().SetNodeID(f.l1.ID).SetIP("192.0.2.12").Save(f.ctx)
	require.NoError(t, e)
	_, e = c.NodeIP.Create().SetNodeID(f.l1.ID).SetIP("192.0.2.13").SetEnabled(false).Save(f.ctx)
	require.NoError(t, e)
	f.save(t, &pb.L2MemberInput{NodeId: f.l2.ID}, &pb.L2MemberInput{NodeId: f.other.ID, ConditionId: f.builtin.ID, Weight: trans.Ptr(uint32(7))})
	b := f.snapshot(t, f.l1)
	require.Equal(t, configbundle.L2SchemaVersion, b.SchemaVersion)
	require.Empty(t, b.Sites)
	require.Empty(t, b.Certificates)
	require.True(t, b.Node.L2Policy.Context.IsOverseas)
	require.Equal(t, []string{"Overseas"}, b.Node.L2Policy.Context.Labels)
	require.Len(t, b.L2.Nodes, 2)
	for _, n := range b.L2.Nodes {
		require.NotEqual(t, additional.IP, n.MainIP)
	}
	pool, e := l2policy.Candidates(b.L2.Configs[0].Members, b.Node.L2Policy.Context)
	require.NoError(t, e)
	require.Equal(t, []l2policy.Candidate{{NodeID: strconv.FormatUint(f.other.ID, 10), Weight: 7}}, pool)
	require.NoError(t, c.Node.UpdateOne(f.other).SetStatus(node.StatusDISABLED).Exec(f.ctx))
	b = f.snapshot(t, f.l1)
	pool, e = l2policy.Candidates(b.L2.Configs[0].Members, b.Node.L2Policy.Context)
	require.NoError(t, e)
	available := map[string]bool{}
	for _, n := range b.L2.Nodes {
		available[n.ID] = n.Available
	}
	require.Empty(t, l2policy.HealthyCandidates(pool, available), "disabled matching pool must go directly to origin, not the unconditional pool")
	l2 := f.snapshot(t, f.l2)
	require.Nil(t, l2.L2)
	require.Len(t, l2.Node.L2Policy.TrustedL1, 1)
	require.Equal(t, []string{"192.0.2.11", "192.0.2.12"}, l2.Node.L2Policy.TrustedL1[0].IPs)
	updated, e := f.nodes.Update(f.ctx, &pb.UpdateNodeRequest{Id: f.l1.ID, Revision: f.l1.Revision, Data: &pb.Node{Labels: []string{"B", " A ", "A", "a"}}, UpdateMask: m301Mask("labels")})
	require.NoError(t, e)
	require.Equal(t, []string{"A", "B", "a"}, updated.Labels)
	for _, n := range []*ent.Node{f.l1, f.l2} {
		state, e := configStateRow(f.ctx, c, n.ID, false)
		require.NoError(t, e)
		require.NotZero(t, state.RequestedGeneration)
	}
	_, e = f.nodes.Update(f.ctx, &pb.UpdateNodeRequest{Id: f.l2.ID, Revision: f.l2.Revision, Data: &pb.Node{AreaId: trans.Ptr(f.overseas.Id)}, UpdateMask: m301Mask("areaId")})
	require.NoError(t, e)
	b = f.snapshot(t, f.l1)
	for _, n := range b.L2.Nodes {
		if n.ID == strconv.FormatUint(f.l2.ID, 10) {
			require.Equal(t, 8081, n.ProbePort)
		}
	}
	// JSON transport keeps all bigint identities as strings. / M4-06, R-L2-03。
	raw, e := protojson.Marshal(updated)
	require.NoError(t, e)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Equal(t, "9007199254740993", decoded["id"])
	filtered, e := f.repo.ListConfigs(f.ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"name__contains":"pool","mode":"L2_MODE_CACHE_ONLY"}`}})
	require.NoError(t, e)
	require.Equal(t, uint64(1), filtered.Total)
}

func TestM406AtomicMemberOutbox(t *testing.T) {
	runM406Atomic(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM406Atomic(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	f := newM406(t, c, driver)
	before := c.ChangeOutbox.Query().CountX(f.ctx)
	reject := true
	c.ChangeOutbox.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			if reject {
				return nil, errors.New("FAKE_M406 forced config outbox failure")
			}
			return next.Mutate(ctx, mutation)
		})
	})
	_, e := f.repo.SaveMembers(f.ctx, &pb.SaveL2MembersRequest{Id: f.config.Id, Revision: f.config.Revision, Members: []*pb.L2MemberInput{{NodeId: f.l2.ID}}})
	require.Error(t, e)
	require.Zero(t, c.L2Member.Query().CountX(f.ctx))
	require.Equal(t, f.config.Revision, c.L2Config.GetX(f.ctx, f.config.Id).Revision)
	require.Equal(t, before, c.ChangeOutbox.Query().CountX(f.ctx))
	reject = false
	f.save(t, &pb.L2MemberInput{NodeId: f.l2.ID})
	require.Equal(t, before+1, c.ChangeOutbox.Query().CountX(f.ctx))
}

func TestM406EmptyInventoryKeepsSchemaV1(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	b := configbundle.Empty(configbundle.Node{ID: "1", Type: "L1", AreaID: "1", IPs: []string{"192.0.2.1"}}, configbundle.Keys{})
	caps, e := (L2SnapshotSource{}).Snapshot(enttest.NewSystemViewerCtx(t.Context()), c, &b)
	require.NoError(t, e)
	require.Empty(t, caps)
	require.Equal(t, configbundle.SchemaVersion, b.SchemaVersion)
	require.Nil(t, b.Node.L2Policy)
	require.Nil(t, b.L2)
}

func TestM406TypedPublicationUsesActualSchemaAndCapability(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	ctx := t.Context()
	n := c.Node.GetX(ctx, f.id)
	target, e := c.Node.Create().SetName("FAKE_M406 publication L2").SetAreaID(n.AreaID).SetMainIP("192.0.2.210").SetType(node.TypeL2).SetStatus(node.StatusENABLED).Save(ctx)
	require.NoError(t, e)
	repo := NewL2Repo(f.r.Store)
	config, e := repo.CreateConfig(ctx, &pb.CreateL2ConfigRequest{Data: &pb.L2Config{Name: trans.Ptr("FAKE_M406 publication pool"), AreaId: &n.AreaID, Mode: trans.Ptr(pb.L2Mode_L2_MODE_GLOBAL), LoadMethod: trans.Ptr(pb.L2LoadMethod_L2_LOAD_METHOD_ROUND_ROBIN)}})
	require.NoError(t, e)
	_, e = repo.SaveMembers(ctx, &pb.SaveL2MembersRequest{Id: config.Id, Revision: config.Revision, Members: []*pb.L2MemberInput{{NodeId: target.ID}}})
	require.NoError(t, e)
	before := c.ChangeOutbox.Query().CountX(ctx)
	require.ErrorContains(t, f.r.RetryPublication(ctx, f.id), "CAPABILITY_UNSUPPORTED")
	require.Equal(t, before, c.ChangeOutbox.Query().CountX(ctx), "failed retry preflight has no speculative publication")
	job := f.next(t)
	in := f.input(t, job)
	require.Equal(t, f.id, in.NodeID)
	_, e = f.r.Build(ctx, job, in)
	require.ErrorContains(t, e, "CAPABILITY_UNSUPPORTED")
	require.Zero(t, c.NodeConfigVersion.Query().CountX(ctx))
	a := c.NodeAgent.Query().Where(nodeagent.NodeIDEQ(f.id)).OnlyX(ctx)
	require.NoError(t, c.NodeAgent.UpdateOne(a).SetSupportedSchemaVersions([]uint32{configbundle.L2SchemaVersion}).SetCapabilities(append(a.Capabilities, configbundle.L2Capability)).Exec(ctx))
	_, e = f.r.Build(ctx, job, in)
	require.NoError(t, e)
	require.NoError(t, f.r.System.FinishTask(ctx, job, f.f.now, nil, ""))
	version, e := f.r.DesiredVersion(ctx, f.id)
	require.NoError(t, e)
	download, e := f.r.Download(ctx, f.id, version)
	require.NoError(t, e)
	defer clear(download.Content)
	require.Equal(t, configbundle.L2SchemaVersion, download.Metadata.Schema)
	b, e := configbundle.Decode(download.Content)
	require.NoError(t, e)
	require.Len(t, b.L2.Configs, 1)
	require.Empty(t, b.Sites)
	require.NoError(t, f.r.RetryPublication(ctx, f.id), "a schema-2 consumer need not claim schema-1 support for actual schema-2 desired content")
}
