//go:build integration

package data

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/pkg/configvalue"

	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

// m608Queue stands in for NodeTaskRepo.Queue (tested in M3-02): it records
// each queued task as an outbox row so progress is read from real statuses.
type m608Queue struct {
	c      *ent.Client
	queued map[uint64]biz.CacheTaskPayload
	kinds  map[uint64]string
	ids    map[uint64]uint64
}

func (q *m608Queue) Queue(ctx context.Context, nodeID uint64, key, kind string, payload []byte, _ biz.TaskOptions) (uint64, error) {
	var p biz.CacheTaskPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return 0, err
	}
	row, err := q.c.Outbox.Create().SetType(biz.NodeTaskOutboxType).SetEventKey(key).SetPayloadCiphertext("TEST-ONLY").SetNextAttemptAt(time.Now()).Save(ctx)
	if err != nil {
		return 0, err
	}
	q.queued[nodeID], q.kinds[nodeID], q.ids[nodeID] = p, kind, row.ID
	return row.ID, nil
}

// M6-08 / R-CACHE-01～03 through the real repository and PostgreSQL.
func TestM608PostgresCacheTasks(t *testing.T) {
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	queue := &m608Queue{c: f.c, queued: map[uint64]biz.CacheTaskPayload{}, kinds: map[uint64]string{}, ids: map[uint64]uint64{}}
	tasks := NewCacheTaskRepo(sites, queue)
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	for _, n := range f.nodes {
		require.NoError(t, f.c.Node.UpdateOneID(n.ID).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Exec(f.ctx))
	}
	_, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "www.example.test", "*.img.example.test"))
	require.NoError(t, err)
	purge := func(owner uint32, kind pb.CacheTaskType, text string) (*pb.CacheTask, error) {
		return tasks.Create(f.ctx, owner, &pb.CreateCacheTaskRequest{Type: kind, Targets: text})
	}

	// R-CACHE-01: a domain outside the caller's sites is refused, by line.
	_, err = purge(m506Other, pb.CacheTaskType_CACHE_TASK_TYPE_PURGE_URL, "https://www.example.test/a.js")
	require.Equal(t, "CACHE_TASK_DOMAIN_NOT_OWNED", s2Reason(t, err))
	_, err = purge(m506Customer, pb.CacheTaskType_CACHE_TASK_TYPE_PURGE_URL, "https://www.example.test/a.js\nhttps://other.example.test/")
	require.Equal(t, "CACHE_TASK_DOMAIN_NOT_OWNED", s2Reason(t, err))
	require.Contains(t, err.Error(), "第 2 行")

	// R-CACHE-03: the task reaches exactly the enabled nodes on the package's lines.
	placement, err := readPackageConfigPlacement(f.ctx, f.c, pkg, f.dns.repo.Nodes.Now())
	require.NoError(t, err)
	want, err := placement.nodes(f.ctx, f.c)
	require.NoError(t, err)
	require.NotEmpty(t, want)
	created, err := purge(m506Customer, pb.CacheTaskType_CACHE_TASK_TYPE_PURGE_URL, "https://www.example.test/a.js\nhttp://x.img.example.test/b.png")
	require.NoError(t, err)
	require.Equal(t, uint32(len(want)), created.NodeTotal)
	require.Equal(t, pb.CacheTaskStatus_CACHE_TASK_STATUS_RUNNING, created.Status)
	require.ElementsMatch(t, want, keys(queue.queued))
	for _, id := range want {
		require.Equal(t, biz.CachePurgeURL, queue.kinds[id])
		require.Equal(t, []string{"http://x.img.example.test/b.png", "https://www.example.test/a.js"}, queue.queued[id].URLs)
		require.Equal(t, created.Id, queue.queued[id].CacheTaskID)
	}
	require.NotContains(t, keys(queue.queued), f.nodes[2].ID, "a node outside the package's lines gets nothing")

	// Progress follows the node tasks: one success and one failure -> FAILED.
	require.NoError(t, f.c.Outbox.UpdateOneID(queue.ids[want[0]]).SetStatus(outbox.StatusSUCCEEDED).Exec(f.ctx))
	for _, id := range want[1:] {
		require.NoError(t, f.c.Outbox.UpdateOneID(queue.ids[id]).SetStatus(outbox.StatusFAILED).Exec(f.ctx))
	}
	list, err := tasks.List(f.ctx, m506Customer, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.Equal(t, uint32(1), list.Items[0].NodeDone)
	require.Equal(t, uint32(len(want)-1), list.Items[0].NodeFailed)
	expect := pb.CacheTaskStatus_CACHE_TASK_STATUS_SUCCEEDED
	if len(want) > 1 {
		expect = pb.CacheTaskStatus_CACHE_TASK_STATUS_FAILED
	}
	require.Equal(t, expect, list.Items[0].Status)
	other, err := tasks.List(f.ctx, m506Other, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Empty(t, other.Items, "users never see each other's records")

	// R-CACHE-02: the daily limit counts URLs and reports what is left.
	require.NoError(t, f.c.ResourceLimit.Create().SetScope("GLOBAL").SetScopeID(0).
		SetValuesJSON(map[string]json.RawMessage{"site": configvalue.Raw(map[string]any{"daily_refresh_urls": 3})}).SetUpdatedBy(1).Exec(f.ctx))
	quota, err := tasks.Quota(f.ctx, m506Customer)
	require.NoError(t, err)
	require.Equal(t, int64(3), quota.Items[0].Limit)
	require.Equal(t, int64(2), quota.Items[0].Used)
	require.Equal(t, int64(1), quota.Items[0].Remaining)
	_, err = purge(m506Customer, pb.CacheTaskType_CACHE_TASK_TYPE_PURGE_URL, "https://www.example.test/c.js\nhttps://www.example.test/d.js")
	require.Equal(t, "CACHE_TASK_QUOTA_EXCEEDED", s2Reason(t, err))
	require.Contains(t, err.Error(), "今日剩余 1 次")
	_, err = purge(m506Customer, pb.CacheTaskType_CACHE_TASK_TYPE_PURGE_URL, "https://www.example.test/c.js")
	require.NoError(t, err)
	// Directory purges and preloads have their own counters.
	_, err = purge(m506Customer, pb.CacheTaskType_CACHE_TASK_TYPE_PURGE_DIR, "https://www.example.test/static/")
	require.NoError(t, err)
	_, err = purge(m506Customer, pb.CacheTaskType_CACHE_TASK_TYPE_PRELOAD_URL, "https://www.example.test/c.js")
	require.NoError(t, err)

	// The admin portal submits for a named user only.
	_, err = tasks.Create(f.ctx, 0, &pb.CreateCacheTaskRequest{Type: pb.CacheTaskType_CACHE_TASK_TYPE_PRELOAD_URL, Targets: "https://www.example.test/"})
	require.Equal(t, "CACHE_TASK_INVALID_REQUEST", s2Reason(t, err))
	all, err := tasks.List(f.ctx, 0, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Len(t, all.Items, 4)
}

func keys[V any](m map[uint64]V) []uint64 {
	out := make([]uint64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
