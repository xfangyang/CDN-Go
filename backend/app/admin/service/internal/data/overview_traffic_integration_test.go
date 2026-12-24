//go:build integration

package data

import (
	"database/sql"
	"os"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/migrations"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/migrate"
	"cdn-go/pkg/usageproto"
)

// R-STAT-09/R-PKG-08：开启二级回源后，二级节点收到的是入口节点的回源请求，
// 概览的请求数、流量和带宽只算访客看到的那一层。
func TestOverviewTrafficLeavesOutTheSecondLayer(t *testing.T) {
	admin := os.Getenv("CDN_TEST_POSTGRES_ADMIN_URL")
	if admin == "" {
		t.Skip("CDN_TEST_POSTGRES_ADMIN_URL is not set")
	}
	db, _ := localPostgres(t, admin)
	ctx := t.Context()
	_, err := db.ExecContext(ctx, `
		CREATE TABLE cdn_usage_minute (node_id bigint, resource_type text, minute timestamptz, requests bigint, bytes_out bigint, user_id bigint, second_layer boolean NOT NULL DEFAULT false);`)
	require.NoError(t, err)
	from := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_usage_minute VALUES
		(1,'site',$1,10,1000,7,false), (2,'site',$1,4,800,7,true), (3,'site',$1,1,50,7,false), (2,'stream',$1,0,25,7,false)`, from)
	require.NoError(t, err)
	var bucket, peak, requests, bytes int64
	var newest time.Time
	require.NoError(t, db.QueryRowContext(ctx, overviewTrafficSQL, from, from.Add(time.Hour), from.Unix(), int64(60), int64(0)).Scan(&bucket, &peak, &requests, &bytes, &newest))
	require.Equal(t, int64(11), requests)
	require.Equal(t, int64(1075), bytes)
	require.Equal(t, int64(1075), peak)
}

// R-STAT-09/R-PKG-08：层级按数据入库时记下。节点之后改为一级或二级，
// 它以前的访客流量仍要计入，以前的二级回源仍不计入。
func TestOverviewTrafficKeepsHistoryWhenANodeChangesTier(t *testing.T) {
	admin := os.Getenv("CDN_TEST_POSTGRES_ADMIN_URL")
	if admin == "" {
		t.Skip("CDN_TEST_POSTGRES_ADMIN_URL is not set")
	}
	db, _ := localPostgres(t, admin)
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, runner.Apply(t.Context(), db))
	require.NoError(t, runner.Check(t.Context(), db))
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	fixture := m302Repository(t, client, "postgres")
	nodeID, err := fixture.agents.RegisterAgent(t.Context(), fixture.request(t, "O"))
	require.NoError(t, err)
	repo := &UsageRepo{Agents: fixture.agents, Telemetry: &NodeMetricRepo{System: fixture.tasks.System}, Sources: []UsageOwnershipSource{m507FixedOwnership(0, 0, true)}}
	first := fixture.now.UTC().Truncate(time.Minute).Add(-5 * time.Minute)
	setType := func(typ node.Type) {
		require.NoError(t, client.Node.UpdateOneID(nodeID).SetType(typ).Exec(appViewer.NewSystemViewerContext(t.Context())))
	}
	store := func(at time.Time, requests uint64) {
		require.NoError(t, repo.StoreUsage(t.Context(), nodeID, []usageproto.Row{{ResourceType: "site", ResourceID: "101", Minute: at.Unix(), Requests: requests, BytesOut: requests * 100}}))
	}
	visitors := func(handle *sql.DB) (requests int64) {
		var bucket, peak, bytes int64
		var newest time.Time
		require.NoError(t, handle.QueryRowContext(t.Context(), overviewTrafficSQL, first, first.Add(time.Hour), first.Unix(), int64(3600), int64(0)).Scan(&bucket, &peak, &requests, &bytes, &newest))
		return requests
	}

	setType(node.TypeL1)
	store(first, 10)
	setType(node.TypeL2)
	store(first.Add(time.Minute), 4)
	require.Equal(t, int64(10), visitors(db))
	setType(node.TypeL1)
	require.Equal(t, int64(10), visitors(db))
	// 节点改层级后重传同一分钟，层级仍以首次入库时为准。
	store(first.Add(time.Minute), 4)
	require.Equal(t, int64(10), visitors(db))
}
