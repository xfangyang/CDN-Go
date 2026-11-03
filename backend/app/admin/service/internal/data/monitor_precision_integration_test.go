//go:build integration && m405_review

package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"database/sql"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"net/url"
	"os"
	"testing"
	"time"
)

// U-063: diagnostic only; no table, migration, fixture or effect is written.
// It demonstrates why the original PG time column alone cannot represent sample identity.
func TestM405PostgresBandwidthTimestampPrecisionBoundary(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("CDN_M405_DEPENDENCIES"))
	require.NoError(t, err)
	var config struct {
		DSN      string `json:"dsn"`
		Database string `json:"database"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, err := url.Parse(config.DSN)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "cdn_go_m405_tests", config.Database)
	require.Equal(t, "/cdn_go_m405_tests", u.Path)
	query := u.Query()
	query.Set("default_transaction_read_only", "on")
	u.RawQuery = query.Encode()
	db, err := sql.Open("pgx", u.String())
	require.NoError(t, err)
	defer db.Close()
	exact := time.Unix(2000000045, 123456789).UTC()
	var stored time.Time
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT $1::timestamptz", exact).Scan(&stored))
	require.True(t, stored.Equal(exact.Truncate(time.Microsecond)))
	require.True(t, exact.After(stored))
	sample := biz.MonitorBandwidthSample{BootID: "FAKE_M405_PRECISION_DIAGNOSTIC", SampledAt: exact, TX: 101, IntervalMS: 1000}
	old := biz.MonitorBandwidthCounters{Exceeded: 1, BootID: sample.BootID, SampledAt: stored, Digest: sample.Digest()}
	next, status := biz.AdvanceMonitorBandwidth(old, sample, exact.Add(time.Second), 100, 3, true)
	t.Logf("read-only precision proof: exact_ns=%d stored_ns=%d; original column-only prior identity classifies exact replay as %s, counter=%d", exact.Nanosecond(), stored.Nanosecond(), status, next.Exceeded)
}

// R-MON-04/U-063: one isolated fresh precision dataset, no historic passed database is reset.
func TestM405PostgresBandwidthPrecision(t *testing.T) {
	db, c := m405PG(t, "precision", true)
	m405Migrate(t, db)
	runM405BandwidthPrecision(t, c, "postgres")
}
