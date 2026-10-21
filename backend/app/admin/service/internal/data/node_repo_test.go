package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeip"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"math"
	"strings"
	"testing"
	"time"
)

func m301Mask(paths ...string) *fieldmaskpb.FieldMask { return &fieldmaskpb.FieldMask{Paths: paths} }
func TestM301InventoryReferencesMasksAndBigint(t *testing.T) {
	runM301Inventory(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM301Inventory(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	ctx := t.Context()
	r := NewNodeRepo(c, driver, nil)
	areas := NewAreaRepo(r)
	a, err := areas.Create(ctx, &pb.CreateAreaRequest{Data: &pb.Area{Name: trans.Ptr("TEST ONLY area")}})
	require.NoError(t, err)
	require.Equal(t, uint32(80), a.GetL2ProbePort())
	require.True(t, a.GetEnabled())
	const big = uint64(9007199254740993)
	largeArea, err := c.Area.Create().SetID(big).SetName("TEST ONLY bigint area").Save(ctx)
	require.NoError(t, err)
	n, err := c.Node.Create().SetID(big).SetAreaID(largeArea.ID).SetName("TEST ONLY node").SetMainIP("192.0.2.1").SetType(node.TypeL1).SetStatus(node.StatusENABLED).Save(ctx)
	require.NoError(t, err)
	d, err := r.Get(ctx, n.ID)
	require.NoError(t, err)
	require.Equal(t, pb.NodeStatus_NODE_STATUS_ENABLED, d.Status)
	require.Error(t, areas.Delete(ctx, largeArea.ID), "real current node reference must block deletion")
	_, err = areas.Update(ctx, &pb.UpdateAreaRequest{Id: a.Id, Revision: a.Revision, Data: &pb.Area{Enabled: trans.Ptr(false)}, UpdateMask: m301Mask("enabled")})
	require.NoError(t, err)
	after, err := areas.Get(ctx, a.Id)
	require.NoError(t, err)
	require.Equal(t, a.GetName(), after.GetName())
	require.Equal(t, uint32(80), after.GetL2ProbePort())
	require.False(t, after.GetEnabled())
	_, err = areas.Update(ctx, &pb.UpdateAreaRequest{Id: a.Id, Revision: a.Revision, Data: &pb.Area{Name: trans.Ptr("stale")}, UpdateMask: m301Mask("name")})
	require.Error(t, err)
	updated, err := r.Update(ctx, &pb.UpdateNodeRequest{Id: n.ID, Revision: d.Revision, Data: &pb.Node{Name: trans.Ptr("TEST ONLY renamed"), BandwidthLimitBps: trans.Ptr(big), MonthlyTrafficLimitBytes: trans.Ptr(big + 2)}, UpdateMask: m301Mask("name", "bandwidthLimitBps", "monthly_traffic_limit_bytes")})
	require.NoError(t, err)
	require.Equal(t, big, updated.GetBandwidthLimitBps())
	require.Equal(t, pb.NodeStatus_NODE_STATUS_ENABLED, updated.Status)
	updated, err = r.Update(ctx, &pb.UpdateNodeRequest{Id: n.ID, Revision: updated.Revision, Data: &pb.Node{}, UpdateMask: m301Mask("monthly_traffic_limit_bytes")})
	require.NoError(t, err)
	require.Nil(t, updated.MonthlyTrafficLimitBytes)
	require.Equal(t, big, updated.GetBandwidthLimitBps())
	for _, field := range []string{"status", "main_ip", "revision", "online", "additional_ips", "agent_version"} {
		_, err = r.Update(ctx, &pb.UpdateNodeRequest{Id: n.ID, Revision: updated.Revision, Data: &pb.Node{}, UpdateMask: m301Mask(field)})
		require.Error(t, err)
	}
	_, err = r.Update(ctx, &pb.UpdateNodeRequest{Id: n.ID, Revision: updated.Revision, Data: &pb.Node{Status: pb.NodeStatus_NODE_STATUS_DISABLED}, UpdateMask: m301Mask("remark")})
	require.Error(t, err)
	_, err = r.Update(ctx, &pb.UpdateNodeRequest{Id: n.ID, Revision: updated.Revision, Data: &pb.Node{AreaId: trans.Ptr(a.Id)}, UpdateMask: m301Mask("area_id")})
	require.Error(t, err, "disabled destination area")
	_, err = r.AddIPs(ctx, &pb.AddNodeIPsRequest{NodeId: n.ID, Revision: updated.Revision, Ips: []string{"192.0.2.1"}})
	require.Error(t, err)
	updated, err = r.AddIPs(ctx, &pb.AddNodeIPsRequest{NodeId: n.ID, Revision: updated.Revision, Ips: []string{"192.0.2.2", "192.0.2.2", " 192.0.2.3 "}})
	require.NoError(t, err)
	require.Len(t, updated.AdditionalIps, 2)
	// R-NODE-01: addresses do not create a second node or agent.
	require.Equal(t, 1, c.Node.Query().CountX(ctx))
	require.Zero(t, c.NodeAgent.Query().CountX(ctx))
	for _, query := range []string{`{"id":"9007199254740993"}`, `{"ip__contains":"192.0.2.2"}`, `{"name__contains":"renamed"}`, `{"status":"NODE_STATUS_ENABLED"}`} {
		list, e := r.List(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: query}})
		require.NoError(t, e)
		require.Equal(t, uint64(1), list.Total)
		require.Equal(t, big, list.Items[0].Id)
		require.Equal(t, big, list.Items[0].GetBandwidthLimitBps())
	}
	for _, query := range []string{`{"id":"18446744073709551615"}`, `{"credential_hash":"x"}`, `{"id__contains":"9"}`, `{"status":"ENABLED"}`, `{"ip__not":"192.0.2.2"}`} {
		_, err = r.List(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: query}})
		require.Error(t, err)
	}
	_, err = r.List(ctx, &paging.PagingRequest{OrderBy: trans.Ptr("credential_ciphertext")})
	require.Error(t, err)
	_, err = r.Get(ctx, math.MaxUint64)
	require.Error(t, err)
	ip := updated.AdditionalIps[0]
	// Primary identity remains immutable; IP metadata has its own revision.
	_, err = r.UpdateIP(ctx, &pb.UpdateNodeIPRequest{NodeId: n.ID, Id: ip.Id, Revision: ip.Revision, Data: &pb.NodeIP{Enabled: trans.Ptr(false), Remark: trans.Ptr("TEST ONLY extra")}, UpdateMask: m301Mask("enabled", "remark")})
	require.NoError(t, err)
	ipRow, err := c.NodeIP.Get(ctx, ip.Id)
	require.NoError(t, err)
	require.False(t, ipRow.Enabled)
	require.Error(t, r.DeleteIP(ctx, &pb.DeleteNodeIPRequest{NodeId: n.ID + 1, Id: ip.Id, Revision: ipRow.Revision}), "cross-node IP must be hidden")
	checks := &m301References{block: true}
	r.References = []NodeReferenceChecks{checks}
	require.Error(t, r.DeleteIP(ctx, &pb.DeleteNodeIPRequest{NodeId: n.ID, Id: ip.Id, Revision: ipRow.Revision}))
	require.False(t, checks.cleaned)
	checks.block = false
	checks.failCleanup = true
	require.Error(t, r.DeleteIP(ctx, &pb.DeleteNodeIPRequest{NodeId: n.ID, Id: ip.Id, Revision: ipRow.Revision}))
	require.True(t, c.NodeIP.Query().Where(nodeip.IDEQ(ip.Id)).ExistX(ctx))
	checks.failCleanup = false
	require.NoError(t, r.DeleteIP(ctx, &pb.DeleteNodeIPRequest{NodeId: n.ID, Id: ip.Id, Revision: ipRow.Revision}))
	require.True(t, checks.cleaned)
	// Inject a final write failure: every preceding IP insert must roll back.
	current, e := r.Get(ctx, n.ID)
	require.NoError(t, e)
	fail := true
	c.Node.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail && m.Op().Is(ent.OpUpdateOne) {
				return nil, errors.New("TEST ONLY final write failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	_, err = r.AddIPs(ctx, &pb.AddNodeIPsRequest{NodeId: n.ID, Revision: current.Revision, Ips: []string{"192.0.2.99"}})
	require.Error(t, err)
	require.False(t, c.NodeIP.Query().Where(nodeip.IPEQ("192.0.2.99")).ExistX(ctx))
	fail = false
	require.NoError(t, c.Node.UpdateOneID(n.ID).SetDeletedAt(time.Now().UTC()).Exec(ctx))
	require.NoError(t, areas.Delete(ctx, largeArea.ID), "historical soft-deleted node does not retain a current area reference")
	_, err = r.Get(ctx, n.ID)
	require.Error(t, err)
	require.Equal(t, 1, c.Node.Query().CountX(ctx), "history remains physically present")
}

type m301References struct{ block, cleaned, failCleanup bool }

func (r *m301References) CheckAreaDeletion(context.Context, *ent.Client, uint64) error { return nil }
func (r *m301References) CheckIPDeletion(context.Context, *ent.Client, *ent.NodeIP) error {
	if r.block {
		return biz.NodeError("IP_IN_USE")
	}
	return nil
}
func (r *m301References) DeleteIPMonitorTargets(context.Context, *ent.Client, *ent.NodeIP) error {
	if r.failCleanup {
		return errors.New("TEST ONLY monitor cleanup failure")
	}
	r.cleaned = true
	return nil
}
func TestM301InstallTokenOnlyStoresHashAndBindsCatalog(t *testing.T) {
	runM301InstallToken(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM301InstallToken(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	ctx := t.Context()
	r := NewNodeRepo(c, driver, nil)
	areas := NewAreaRepo(r)
	repo := NewInstallTokenRepo(r)
	a, err := areas.Create(ctx, &pb.CreateAreaRequest{Data: &pb.Area{Name: trans.Ptr("TEST ONLY token area")}})
	require.NoError(t, err)
	f, err := testnodeartifacts.Create(t.TempDir())
	require.NoError(t, err)
	catalog, err := nodeartifacts.Load(f.ConfigFile, f.Public)
	require.NoError(t, err)
	usecase := &biz.InstallTokenUsecase{Repository: repo, Catalog: catalog, TTL: biz.DefaultInstallTokenTTL, Now: r.Now}
	issued, err := usecase.Issue(ctx, 1, &pb.IssueInstallTokenRequest{AreaId: a.Id, ReleaseVersion: testnodeartifacts.Version})
	require.NoError(t, err)
	require.NotEmpty(t, issued.Token)
	require.False(t, issued.InstallationReady)
	require.Len(t, issued.Data.Files, 3)
	row, err := c.InstallToken.Get(ctx, issued.Data.Id)
	require.NoError(t, err)
	require.Equal(t, biz.InstallTokenHash(issued.Token), row.TokenHash)
	require.NotEqual(t, issued.Token, row.TokenHash)
	require.Nil(t, row.ConsumedAt)
	require.Equal(t, 24*time.Hour, row.ExpiresAt.Sub(row.CreatedAt))
	require.Zero(t, c.Node.Query().CountX(ctx))
	require.Error(t, areas.Delete(ctx, a.Id), "live installation intent is a current area reference")
	dto, err := repo.Get(ctx, row.ID)
	require.NoError(t, err)
	raw, err := protojson.Marshal(dto)
	require.NoError(t, err)
	require.NotContains(t, string(raw), issued.Token)
	require.NotContains(t, string(raw), row.TokenHash)
	list, err := repo.List(ctx, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Equal(t, uint64(1), list.Total)
	for _, query := range []string{`{"token_hash":"x"}`, `{"files":"x"}`, `{"created_by":"1"}`} {
		_, err = repo.List(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: query}})
		require.Error(t, err)
	}
	require.True(t, biz.InstallTokenUsable(row.ExpiresAt, nil, row.ExpiresAt.Add(-time.Nanosecond)))
	require.False(t, biz.InstallTokenUsable(row.ExpiresAt, nil, row.ExpiresAt))
	consumed := row.CreatedAt
	require.False(t, biz.InstallTokenUsable(row.ExpiresAt, &consumed, row.CreatedAt))
	release, err := catalog.Get(testnodeartifacts.Version)
	require.NoError(t, err)
	release.ManifestSHA256 = strings.Repeat("a", 64)
	_, err = repo.Issue(ctx, 1, a.Id, strings.Repeat("b", 64), release, row.CreatedAt, row.ExpiresAt)
	require.Error(t, err, "version binding remains immutable across restart")
	_, err = usecase.Issue(ctx, 1, &pb.IssueInstallTokenRequest{AreaId: a.Id + 999, ReleaseVersion: testnodeartifacts.Version})
	require.Error(t, err)
	r.Now = func() time.Time { return row.ExpiresAt }
	require.NoError(t, areas.Delete(ctx, a.Id), "expired intent retains history without blocking deletion forever")
}
func TestM301DirectWritesHonorReadOnlyLicense_R_LIC_05(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	customer := m202Repository(t, c, "sqlite3")
	license, _ := m206Runtime(t, customer)
	r := NewNodeRepo(c, "sqlite3", license)
	_, err := NewAreaRepo(r).Create(t.Context(), &pb.CreateAreaRequest{Data: &pb.Area{Name: trans.Ptr("TEST ONLY denied")}})
	require.Error(t, err)
	require.True(t, biz.IsLicenseReadOnly(err))
	require.Zero(t, c.Area.Query().CountX(t.Context()))
}
