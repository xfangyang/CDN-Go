package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/activeban"
	"cdn-go/app/admin/service/internal/data/enttest"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
)

type queuedUnblock struct {
	node      uint64
	key, kind string
	payload   biz.UnblockPayload
}

type recordingQueue struct {
	items []queuedUnblock
}

func (q *recordingQueue) Queue(_ context.Context, nodeID uint64, key, kind string, payload []byte, _ biz.TaskOptions) (uint64, error) {
	var p biz.UnblockPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return 0, err
	}
	q.items = append(q.items, queuedUnblock{nodeID, key, kind, p})
	return uint64(len(q.items)), nil
}

type banFixture struct {
	ctx   context.Context
	c     *ent.Client
	repo  *BanRepo
	queue *recordingQueue
	now   time.Time
	// site ids of two customers
	siteA, siteB uint64
}

const (
	banUserA = uint64(11)
	banUserB = uint64(12)
)

// banTestClient is an in-memory SQLite client without foreign keys: the ban tables only need a
// site row with its owner, not the package, line and DNS rows a real site hangs on.
func banTestClient(t *testing.T) *ent.Client {
	t.Helper()
	db, err := sql.Open("sqlite", fmt.Sprintf("file:ban_%d?mode=memory&cache=shared&_pragma=foreign_keys(1)", time.Now().UnixNano()))
	require.NoError(t, err)
	db.SetMaxOpenConns(1) // one connection, so the pragma below holds for every statement
	t.Cleanup(func() { _ = db.Close() })
	drv := entsql.OpenDB(dialect.SQLite, db)
	client := ent.NewClient(ent.Driver(drv))
	t.Cleanup(func() { _ = client.Close() })
	enttest.CreateSQLiteSchema(t, client)
	_, err = db.Exec("PRAGMA foreign_keys=OFF")
	require.NoError(t, err)
	return client
}

func newBanFixture(t *testing.T) *banFixture {
	t.Helper()
	c := banTestClient(t)
	f := &banFixture{ctx: enttest.NewSystemViewerCtx(t.Context()), c: c, queue: &recordingQueue{},
		now: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)}
	nodes := NewNodeRepo(c, "sqlite3", nil)
	nodes.Now = func() time.Time { return f.now }
	f.repo = NewBanRepo(nodes, f.queue)
	make := func(owner uint64, domain string) uint64 {
		s, err := c.Site.Create().SetUserID(owner).SetUserPackageID(1).SetSettings([]byte(`{}`)).Save(f.ctx)
		require.NoError(t, err)
		require.NoError(t, c.SiteDomain.Create().SetSiteID(s.ID).SetDomain(domain).Exec(f.ctx))
		return s.ID
	}
	f.siteA, f.siteB = make(banUserA, "a.example.test"), make(banUserB, "b.example.test")
	return f
}

func (f *banFixture) event(site uint64, ip string, seconds uint32, ago time.Duration) *agentpb.BanEvent {
	return &agentpb.BanEvent{Ip: ip, Site: fmt.Sprint(site), RuleRef: "r1", Seconds: seconds, BannedAt: f.now.Add(-ago).Unix()}
}

func TestM707IngestMergesTheSameClientAndSkipsWhatIsNotValid(t *testing.T) { // §9.12 封禁事件上报
	f := newBanFixture(t)
	accepted, err := f.repo.Ingest(f.ctx, 5, []*agentpb.BanEvent{
		f.event(f.siteA, "203.0.113.9", 600, time.Minute),
		f.event(f.siteA, "2001:db8:1:2:aaaa:bbbb:cccc:dddd", 600, time.Minute),
		f.event(999, "203.0.113.9", 600, 0),                  // no such site
		{Ip: "nope", Site: fmt.Sprint(f.siteA), Seconds: 60}, // not an address
		f.event(f.siteA, "203.0.113.50", 0, 0),               // no duration
	})
	require.NoError(t, err)
	require.Equal(t, uint32(2), accepted)

	// The same client on the same site, from another node and later: one row, both nodes, longer.
	_, err = f.repo.Ingest(f.ctx, 6, []*agentpb.BanEvent{f.event(f.siteA, "203.0.113.9", 3600, 0)})
	require.NoError(t, err)
	// Reporting again changes nothing. / the report may be retried
	_, err = f.repo.Ingest(f.ctx, 6, []*agentpb.BanEvent{f.event(f.siteA, "203.0.113.9", 3600, 0)})
	require.NoError(t, err)
	rows, err := f.c.ActiveBan.Query().Order(ent.Asc(activeban.FieldID)).All(f.ctx)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, []uint64{5, 6}, rows[0].NodeIds)
	require.Equal(t, f.now.Add(time.Hour), rows[0].ExpiresAt)
	require.Equal(t, banUserA, rows[0].UserID)
	require.Equal(t, "2001:db8:1:2::/64", rows[1].Network, "an IPv6 client is banned by its /64")

	// After the ban ended, the same client starts a new row: that is the history.
	f.now = f.now.Add(2 * time.Hour)
	_, err = f.repo.Ingest(f.ctx, 5, []*agentpb.BanEvent{f.event(f.siteA, "203.0.113.9", 60, 0)})
	require.NoError(t, err)
	n, err := f.c.ActiveBan.Query().Where(activeban.NetworkEQ("203.0.113.9")).Count(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 2, n)
}

func TestM707EndedBansAreKeptForThirtyDays(t *testing.T) {
	f := newBanFixture(t)
	_, err := f.repo.Ingest(f.ctx, 5, []*agentpb.BanEvent{f.event(f.siteA, "203.0.113.9", 60, 0)})
	require.NoError(t, err)
	f.now = f.now.AddDate(0, 0, biz.BanHistoryDays-1)
	_, err = f.repo.Ingest(f.ctx, 5, nil)
	require.NoError(t, err)
	n, _ := f.c.ActiveBan.Query().Count(f.ctx)
	require.Equal(t, 1, n)
	f.now = f.now.AddDate(0, 0, 2)
	_, err = f.repo.Ingest(f.ctx, 5, nil)
	require.NoError(t, err)
	n, _ = f.c.ActiveBan.Query().Count(f.ctx)
	require.Equal(t, 0, n)
}

func TestM707ListSeparatesCurrentFromHistoryAndScopesToTheOwner(t *testing.T) {
	f := newBanFixture(t)
	_, err := f.repo.Ingest(f.ctx, 5, []*agentpb.BanEvent{
		f.event(f.siteA, "203.0.113.9", 600, 0),
		f.event(f.siteA, "203.0.113.10", 60, 10*time.Minute), // ended
		f.event(f.siteB, "203.0.113.11", 600, 0),
	})
	require.NoError(t, err)
	current, err := f.repo.List(f.ctx, banUserA, &pb.ListBansRequest{View: pb.BanView_BAN_VIEW_CURRENT})
	require.NoError(t, err)
	require.Equal(t, uint64(1), current.Total)
	require.Equal(t, "203.0.113.9", current.Items[0].Ip)
	require.Equal(t, "a.example.test", current.Items[0].SiteDomain)
	require.Equal(t, pb.BanState_BAN_STATE_ACTIVE, current.Items[0].State)
	history, err := f.repo.List(f.ctx, banUserA, &pb.ListBansRequest{View: pb.BanView_BAN_VIEW_HISTORY})
	require.NoError(t, err)
	require.Equal(t, uint64(1), history.Total)
	require.Equal(t, pb.BanState_BAN_STATE_EXPIRED, history.Items[0].State)
	// The user portal cannot look at another customer's site, whatever it asks for.
	other, err := f.repo.List(f.ctx, banUserA, &pb.ListBansRequest{View: pb.BanView_BAN_VIEW_CURRENT, SiteId: f.siteB, UserId: banUserB})
	require.NoError(t, err)
	require.Zero(t, other.Total)
	// The admin portal sees both, and can filter by address.
	all, err := f.repo.List(f.ctx, 0, &pb.ListBansRequest{View: pb.BanView_BAN_VIEW_CURRENT})
	require.NoError(t, err)
	require.Equal(t, uint64(2), all.Total)
	byIP, err := f.repo.List(f.ctx, 0, &pb.ListBansRequest{View: pb.BanView_BAN_VIEW_CURRENT, Ip: "203.0.113.11"})
	require.NoError(t, err)
	require.Equal(t, uint64(1), byIP.Total)
	_, err = f.repo.List(f.ctx, 0, &pb.ListBansRequest{Ip: "bad"})
	require.Error(t, err)
}

func TestM707UnblockSendsNodeTasksAndEndsTheBan(t *testing.T) { // §9.12 解封任务
	f := newBanFixture(t)
	_, err := f.repo.Ingest(f.ctx, 5, []*agentpb.BanEvent{f.event(f.siteA, "203.0.113.9", 600, 0), f.event(f.siteA, "203.0.113.10", 600, 0)})
	require.NoError(t, err)
	_, err = f.repo.Ingest(f.ctx, 6, []*agentpb.BanEvent{f.event(f.siteA, "203.0.113.9", 600, 0)})
	require.NoError(t, err)

	// Another customer cannot lift it, and cannot tell the site exists.
	_, err = f.repo.Unblock(f.ctx, banUserB, banUserB, &pb.UnblockRequest{Kind: pb.UnblockKind_UNBLOCK_KIND_IP, SiteId: f.siteA, Ip: "203.0.113.9"})
	require.ErrorContains(t, err, "网站不存在")
	_, err = f.repo.Unblock(f.ctx, banUserA, banUserA, &pb.UnblockRequest{Kind: pb.UnblockKind_UNBLOCK_KIND_IP, SiteId: f.siteA, Ip: "203.0.113.77"})
	require.ErrorContains(t, err, "没有找到")
	_, err = f.repo.Unblock(f.ctx, banUserA, banUserA, &pb.UnblockRequest{SiteId: f.siteA})
	require.ErrorContains(t, err, "解封")
	require.Empty(t, f.queue.items)

	task, err := f.repo.Unblock(f.ctx, banUserA, banUserA, &pb.UnblockRequest{Kind: pb.UnblockKind_UNBLOCK_KIND_IP, SiteId: f.siteA, Ip: "203.0.113.9"})
	require.NoError(t, err)
	require.Equal(t, []string{"203.0.113.9"}, task.Ips)
	require.Equal(t, uint32(2), task.NodeTotal)
	require.Len(t, f.queue.items, 2, "one task for each node that carried the ban")
	require.Equal(t, "UNBLOCK_IP", f.queue.items[0].kind)
	require.Equal(t, biz.UnblockPayload{SiteID: f.siteA, IPs: []string{"203.0.113.9"}}, f.queue.items[0].payload)
	require.Equal(t, []uint64{5, 6}, []uint64{f.queue.items[0].node, f.queue.items[1].node})
	require.NotEqual(t, f.queue.items[0].key, f.queue.items[1].key)
	stored, err := f.c.UnblockTask.Get(f.ctx, task.Id)
	require.NoError(t, err)
	require.Equal(t, []uint64{1, 2}, stored.NodeTaskIds)
	require.Equal(t, banUserA, stored.RequestedBy)

	current, err := f.repo.List(f.ctx, banUserA, &pb.ListBansRequest{View: pb.BanView_BAN_VIEW_CURRENT})
	require.NoError(t, err)
	require.Equal(t, uint64(1), current.Total, "the lifted ban is no longer current")
	history, err := f.repo.List(f.ctx, banUserA, &pb.ListBansRequest{View: pb.BanView_BAN_VIEW_HISTORY})
	require.NoError(t, err)
	require.Equal(t, pb.BanState_BAN_STATE_LIFTED, history.Items[0].State)
	_, err = f.repo.Unblock(f.ctx, banUserA, banUserA, &pb.UnblockRequest{Kind: pb.UnblockKind_UNBLOCK_KIND_IP, SiteId: f.siteA, Ip: "203.0.113.9"})
	require.ErrorContains(t, err, "没有找到", "a lifted ban cannot be lifted twice")

	// The whole site: every remaining ban.
	whole, err := f.repo.Unblock(f.ctx, 0, 1, &pb.UnblockRequest{Kind: pb.UnblockKind_UNBLOCK_KIND_SITE, SiteId: f.siteA})
	require.NoError(t, err)
	require.Equal(t, []string{"203.0.113.10"}, whole.Ips)
	require.Equal(t, "UNBLOCK_SITE", f.queue.items[len(f.queue.items)-1].kind)
}

func TestM707UnblockSplitsALongListIntoNodeTasks(t *testing.T) {
	f := newBanFixture(t)
	var events []*agentpb.BanEvent
	for i := range biz.MaxUnblockIPs + 5 {
		events = append(events, f.event(f.siteA, fmt.Sprintf("10.%d.%d.%d", i/65536, (i/256)%256, i%256), 600, 0))
	}
	for start := 0; start < len(events); start += biz.MaxBanEvents {
		_, err := f.repo.Ingest(f.ctx, 5, events[start:min(start+biz.MaxBanEvents, len(events))])
		require.NoError(t, err)
	}
	_, err := f.repo.Unblock(f.ctx, banUserA, banUserA, &pb.UnblockRequest{Kind: pb.UnblockKind_UNBLOCK_KIND_SITE, SiteId: f.siteA})
	require.NoError(t, err)
	require.Len(t, f.queue.items, 2)
	require.Len(t, f.queue.items[0].payload.IPs, biz.MaxUnblockIPs)
	require.Len(t, f.queue.items[1].payload.IPs, 5)
}

func TestM707StatsCountCurrentTotalReasonsAndDays(t *testing.T) { // 拉黑统计
	f := newBanFixture(t)
	_, err := f.repo.Ingest(f.ctx, 5, []*agentpb.BanEvent{
		f.event(f.siteA, "203.0.113.9", 600, 0),
		f.event(f.siteA, "203.0.113.10", 60, 36*time.Hour),
		f.event(f.siteB, "203.0.113.11", 600, 0),
		{Ip: "203.0.113.12", Site: fmt.Sprint(f.siteA), Seconds: 600, Reason: "WAF", BannedAt: f.now.Unix()},
	})
	require.NoError(t, err)
	stats, err := f.repo.Stats(f.ctx, banUserA, &pb.BanStatsRequest{Days: 3})
	require.NoError(t, err)
	require.Equal(t, uint64(2), stats.Current)
	require.Equal(t, uint64(3), stats.Total)
	require.Equal(t, uint64(3), stats.DistinctIps)
	require.Len(t, stats.Days, 3)
	require.Equal(t, uint64(2), stats.Days[2].Count)
	require.Equal(t, uint64(1), stats.Days[0].Count)
	require.Zero(t, stats.Days[1].Count)
	require.Equal(t, "CC", stats.Reasons[0].Reason)
	require.Equal(t, uint64(2), stats.Reasons[0].Count)
	all, err := f.repo.Stats(f.ctx, 0, &pb.BanStatsRequest{})
	require.NoError(t, err)
	require.Equal(t, uint64(4), all.Total)
	one, err := f.repo.Stats(f.ctx, 0, &pb.BanStatsRequest{SiteId: f.siteB})
	require.NoError(t, err)
	require.Equal(t, uint64(1), one.Total)
	require.Len(t, one.Days, 7)
}
