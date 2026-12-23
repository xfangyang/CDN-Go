//go:build integration

package data

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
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
		CREATE TABLE cdn_node (id bigint PRIMARY KEY, type text);
		CREATE TABLE cdn_usage_minute (node_id bigint, resource_type text, minute timestamptz, requests bigint, bytes_out bigint, user_id bigint);
		INSERT INTO cdn_node VALUES (1, 'L1'), (2, 'L2'), (3, NULL);`)
	require.NoError(t, err)
	from := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	_, err = db.ExecContext(ctx, `INSERT INTO cdn_usage_minute VALUES
		(1,'site',$1,10,1000,7), (2,'site',$1,4,800,7), (3,'site',$1,1,50,7), (2,'stream',$1,0,25,7)`, from)
	require.NoError(t, err)
	var bucket, peak, requests, bytes int64
	var newest time.Time
	require.NoError(t, db.QueryRowContext(ctx, overviewTrafficSQL, from, from.Add(time.Hour), from.Unix(), int64(60), int64(0)).Scan(&bucket, &peak, &requests, &bytes, &newest))
	require.Equal(t, int64(11), requests)
	require.Equal(t, int64(1075), bytes)
	require.Equal(t, int64(1075), peak)
}
