package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/esx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tx7do/go-utils/trans"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

func TestM311MonitorQueryValidation(t *testing.T) {
	now := time.Now().UTC()
	for _, raw := range []string{`{"rank_by__eq":"bandwidth","range_minutes__eq":5}`, `{}`, `{"range_minutes":10,"rank_by":"cpu","name__contains":"edge","area_id":"1"}`, `{"start":"2026-10-24T00:00:00Z","end":"2026-10-24T00:05:00Z"}`} {
		req, a, b, _, e := monitorQuery(&paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: raw}}, now)
		require.NoError(t, e)
		require.NotNil(t, req)
		require.False(t, a.After(b))
	}
	for _, raw := range []string{`{"rank_by":"unknown"}`, `{"range_minutes":11}`, `{"start":"bad"}`, `{"start":"2026-10-24T00:00:00Z"}`, `{"user_id":1}`, `{"$or":[{"rank_by":"cpu"},{"id":1}]}`, `{"rank_by__contains":"cpu"}`} {
		_, _, _, _, e := monitorQuery(&paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: raw}}, now)
		require.Error(t, e)
	}
	_, _, _, _, e := monitorQuery(nil, now)
	require.Error(t, e)
}

type monitorFake struct {
	pages []esx.Page
	err   error
	calls int
}

func (f *monitorFake) LatestPage(context.Context, string, string, time.Time, time.Time, string) (esx.Page, error) {
	f.calls++
	if f.err != nil {
		return esx.Page{}, f.err
	}
	if len(f.pages) == 0 {
		return esx.Page{}, nil
	}
	p := f.pages[0]
	f.pages = f.pages[1:]
	return p, nil
}
func TestM311ReaderPagesAndFailure(t *testing.T) {
	now := time.Now()
	fake := &monitorFake{pages: []esx.Page{{Documents: []json.RawMessage{json.RawMessage(`{}`)}, After: "next"}, {Documents: []json.RawMessage{json.RawMessage(`{}`)}}}}
	r := &NodeMonitorRepo{Reader: fake}
	rows, e := r.documents(t.Context(), "cdn-node-metric", 1, now, now.Add(time.Hour))
	require.NoError(t, e)
	require.Len(t, rows, 2)
	require.Equal(t, 2, fake.calls)
	fake.pages = []esx.Page{{After: "repeat"}, {After: "repeat"}}
	_, e = r.documents(t.Context(), "cdn-node-metric", 1, now, now.Add(time.Hour))
	require.Error(t, e)
	fake.err = errors.New("TEST ONLY unavailable")
	_, e = r.documents(t.Context(), "cdn-node-metric", 1, now, now.Add(time.Hour))
	require.Error(t, e)
	r.Reader = nil
	_, e = r.documents(t.Context(), "cdn-node-metric", 1, now, now.Add(time.Hour))
	require.Error(t, e)
}
func TestM311InventoryFilterRunsBeforeTelemetry(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m302Repository(t, c, "sqlite3")
	id, e := f.agents.RegisterAgent(t.Context(), f.request(t, "T"))
	require.NoError(t, e)
	fake := &monitorFake{}
	r := &NodeMonitorRepo{Nodes: f.agents.Store, Reader: fake}
	result, e := r.List(t.Context(), &paging.PagingRequest{})
	require.NoError(t, e)
	require.Equal(t, uint64(1), result.Total)
	require.Equal(t, id, result.Items[0].NodeId)
	require.Nil(t, result.Items[0].Latest)
	require.Nil(t, result.Items[0].BusinessBytesOut)
	fake.calls = 0
	result, e = r.List(t.Context(), &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"name__contains":"NONEXISTENT","rank_by":"cpu"}`}})
	require.NoError(t, e)
	require.Zero(t, result.Total)
	require.Zero(t, fake.calls)
}

// R-NODE-05 / U-051: historical metrics cannot override the live heartbeat boundary.
func TestM311HeartbeatBoundaryAndPendingSync(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m302Repository(t, c, "sqlite3")
	id, e := f.agents.RegisterAgent(t.Context(), f.request(t, "T"))
	require.NoError(t, e)
	require.NoError(t, f.agents.HeartbeatAgent(t.Context(), id, m302Heartbeat()))
	require.NoError(t, c.ConfigState.Create().SetNodeID(id).SetRequestedGeneration(1).Exec(t.Context()))
	r := &NodeMonitorRepo{Nodes: f.agents.Store, Reader: &monitorFake{}}
	f.now = f.now.Add(60 * time.Second)
	result, e := r.Metrics(t.Context(), &pb.NodeMonitorMetricsRequest{NodeId: id})
	require.NoError(t, e)
	require.True(t, result.Node.Online)
	require.True(t, result.Node.PendingSync)
	require.Nil(t, result.Node.Latest)
	f.now = f.now.Add(time.Nanosecond)
	result, e = r.Metrics(t.Context(), &pb.NodeMonitorMetricsRequest{NodeId: id})
	require.NoError(t, e)
	require.False(t, result.Node.Online)
	require.True(t, result.Node.PendingSync)
}

type rankedMonitorReader struct{ stamp time.Time }

func (r rankedMonitorReader) LatestPage(_ context.Context, stream, id string, _, _ time.Time, _ string) (esx.Page, error) {
	if stream == "cdn-stat-minute" {
		return esx.Page{}, nil
	}
	n, _ := strconv.ParseUint(id, 10, 64)
	raw := json.RawMessage(fmt.Sprintf(`{"document_id":"sample-%s","revision":1,"node_id":"%s","@timestamp":%q,"cpu_percent":%d,"load_one":%d,"connections":%d,"network_sent_bps":%d}`, id, id, r.stamp.Format(time.RFC3339Nano), n%100, n, 9007199254740992+n, n))
	return esx.Page{Documents: []json.RawMessage{raw}}, nil
}

// R-STAT-01 / U-051: rank the entire filtered inventory, then paginate, preserving uint64 order.
func TestM311RanksBeyondInventoryPageAndExactConnections(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	ctx := t.Context()
	a := c.Area.Create().SetName("TEST ONLY monitor").SaveX(ctx)
	for i := 1; i <= 105; i++ {
		c.Node.Create().SetID(uint64(i)).SetName(fmt.Sprintf("TEST ONLY node %d", i)).SetAreaID(a.ID).SetMainIP("192.0.2.1").SetStatus(node.StatusENABLED).SaveX(ctx)
	}
	now := time.Now().UTC()
	nr := NewNodeRepo(c, "sqlite3", nil)
	nr.Now = func() time.Time { return now }
	r := &NodeMonitorRepo{Nodes: nr, Reader: rankedMonitorReader{now.Add(-time.Minute)}}
	for _, rank := range []string{"connections", "bandwidth", "load"} {
		result, e := r.List(ctx, &paging.PagingRequest{Page: trans.Ptr(uint32(1)), PageSize: trans.Ptr(uint32(2)), FilteringType: &paging.PagingRequest_Query{Query: fmt.Sprintf(`{"rank_by":"%s"}`, rank)}})
		require.NoError(t, e)
		require.Equal(t, uint64(105), result.Total)
		require.Len(t, result.Items, 2)
		require.Equal(t, uint64(105), result.Items[0].NodeId)
		require.Equal(t, uint64(104), result.Items[1].NodeId)
	}
	result, e := r.List(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"id":1,"rank_by":"cpu"}`}})
	require.NoError(t, e)
	require.Equal(t, uint64(1), result.Total)
	require.NoError(t, c.Node.UpdateOneID(1).SetDeletedAt(now).Exec(ctx))
	_, e = r.Metrics(ctx, &pb.NodeMonitorMetricsRequest{NodeId: 1})
	require.Error(t, e)
}
