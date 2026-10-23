//go:build integration

package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/pkg/esx"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"fmt"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// U-051 / R-STAT-01/03/07/09: real PostgreSQL inventory + TLS ES immutable revisions.
// Reuses the persisted successful fixture; never deletes earlier milestone data.
func TestM311RealPostgresAndES(t *testing.T) {
	directory := os.Getenv("CDN_M311_REVIEW_DIR")
	if directory == "" {
		t.Skip("CDN_M311_REVIEW_DIR required for retained real dependencies")
	}
	read := func(name string, target any) {
		raw, e := os.ReadFile(filepath.Join(directory, name))
		require.NoError(t, e)
		require.NoError(t, json.Unmarshal(raw, target))
	}
	var deps struct {
		DSN string `json:"dsn"`
	}
	read("dependencies.json", &deps)
	db, e := sql.Open("pgx", deps.DSN)
	require.NoError(t, e)
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { require.NoError(t, c.Close()) })
	var cfg struct {
		URL, Username string
		CAFile        string `json:"ca_file"`
		Password      string `json:"master_password"`
	}
	read("es.json", &cfg)
	es, e := esx.New(esx.Config{URL: cfg.URL, CAFile: cfg.CAFile, Username: cfg.Username, Password: cfg.Password})
	require.NoError(t, e)
	t.Cleanup(es.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	const id uint64 = 9311001
	var fixture struct {
		Start, End time.Time
		NodeID     uint64 `json:"nodeId"`
	}
	manifest := filepath.Join(directory, "monitor.json")
	if raw, e := os.ReadFile(manifest); e == nil {
		require.NoError(t, json.Unmarshal(raw, &fixture))
	} else {
		require.True(t, os.IsNotExist(e))
		fixture.Start = time.Now().UTC().Truncate(time.Minute).Add(-2 * time.Minute)
		fixture.End = fixture.Start.Add(5 * time.Minute)
		fixture.NodeID = id
		raw, e := json.Marshal(fixture)
		require.NoError(t, e)
		require.NoError(t, os.WriteFile(manifest, raw, 0600))
	}
	a, e := c.Area.Query().First(ctx)
	require.NoError(t, e)
	for i := uint64(0); i < 2; i++ {
		exists, e := c.Node.Query().Where(node.IDEQ(id + i)).Exist(ctx)
		require.NoError(t, e)
		if !exists {
			_, e = c.Node.Create().SetID(id + i).SetAreaID(a.ID).SetName(fmt.Sprintf("TEST ONLY M311 %d", i)).SetMainIP(fmt.Sprintf("192.0.2.%d", 111+i)).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Save(ctx)
			require.NoError(t, e)
		}
	}
	nr := NewNodeRepo(c, "postgres", nil)
	nr.Now = func() time.Time { return fixture.End }
	r := &NodeMonitorRepo{Nodes: nr, Reader: es}
	if _, e = os.Stat(filepath.Join(directory, "CORE_SUCCESS")); os.IsNotExist(e) {
		write := func(stream, key string, revision int64, d map[string]any) {
			d["node_id"] = strconv.FormatUint(id, 10)
			sum := sha256.Sum256([]byte("TEST_ONLY_M311_" + key))
			raw, e := json.Marshal(d)
			require.NoError(t, e)
			require.NoError(t, es.Write(ctx, stream, hex.EncodeToString(sum[:]), revision, raw))
		}
		stamp := fixture.Start.Format(time.RFC3339)
		for rev := int64(1); rev <= 2; rev++ {
			write("cdn-node-metric", "metric", rev, map[string]any{"@timestamp": stamp, "cpu_percent": float64(95 - rev*10), "load_one": float64(rev), "connections": 100 * rev, "network_sent_bps": float64(1000 - rev*100), "network_received_bps": float64(300)})
		}
		write("cdn-node-metric", "reset", 1, map[string]any{"@timestamp": fixture.Start.Add(time.Minute).Format(time.RFC3339), "cpu_percent": float64(15), "load_one": float64(1), "connections": uint64(50), "network_counter_reset": true})
		for rev := int64(1); rev <= 2; rev++ {
			write("cdn-stat-minute", "site", rev, map[string]any{"@timestamp": stamp, "resource_type": "site", "resource_id": "TEST_ONLY_M311_SITE", "bytes_out": uint64(600 * rev), "body_bytes_out": uint64(1)})
		}
		write("cdn-stat-minute", "stream", 1, map[string]any{"@timestamp": stamp, "resource_type": "stream", "resource_id": "TEST_ONLY_M311_STREAM", "bytes_out": uint64(1800), "body_bytes_out": uint64(1)})
		write("cdn-stat-minute", "next", 1, map[string]any{"@timestamp": fixture.Start.Add(time.Minute).Format(time.RFC3339), "resource_type": "site", "resource_id": "TEST_ONLY_M311_SITE", "bytes_out": uint64(600)})
	}
	result, e := r.Metrics(ctx, &pb.NodeMonitorMetricsRequest{NodeId: id, Start: timestamppb.New(fixture.Start), End: timestamppb.New(fixture.End)})
	require.NoError(t, e)
	require.Len(t, result.Samples, 2)
	require.Len(t, result.Minutes, 2)
	require.Equal(t, float64(15), result.Node.Latest.GetCpuPercent())
	require.Equal(t, float64(800), result.Node.GetNetworkSentPeakBps())
	require.Nil(t, result.Node.Latest.NetworkSentBps)
	require.Equal(t, uint64(3600), result.Node.GetBusinessBytesOut())
	require.Equal(t, float64(400), result.Node.GetBusinessPeakBps())
	require.False(t, result.Node.Online, "historical samples never mark live health")
	empty, e := r.Metrics(ctx, &pb.NodeMonitorMetricsRequest{NodeId: id + 1, Start: timestamppb.New(fixture.Start), End: timestamppb.New(fixture.End)})
	require.NoError(t, e)
	require.Nil(t, empty.Node.BusinessBytesOut)
	require.Nil(t, empty.Node.Latest)
	query := fmt.Sprintf(`{"name__contains":"TEST ONLY M311","start":%q,"end":%q,"rank_by":"cpu"}`, fixture.Start.Format(time.RFC3339), fixture.End.Format(time.RFC3339))
	ranked, e := r.List(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: query}})
	require.NoError(t, e)
	require.Equal(t, uint64(2), ranked.Total)
	require.Equal(t, id, ranked.Items[0].NodeId)
	require.NoError(t, os.WriteFile(filepath.Join(directory, "CORE_SUCCESS"), []byte("M3-11 real PG/ES latest revisions, minute merge, filtering, rank and missing-state passed\n"), 0600))
}
