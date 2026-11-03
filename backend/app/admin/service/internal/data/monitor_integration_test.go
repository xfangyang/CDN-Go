//go:build integration && m405_review

package data

import (
	atlas "ariga.io/atlas/sql/migrate"
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorresult"
	"cdn-go/app/admin/service/internal/data/ent/monitorround"
	"cdn-go/app/admin/service/migrations"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/migrate"
	"database/sql"
	"encoding/json"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func m405PG(t *testing.T, suffix string, create bool) (*sql.DB, *ent.Client) {
	t.Helper()
	raw, e := os.ReadFile(os.Getenv("CDN_M405_DEPENDENCIES"))
	require.NoError(t, e, "explicit fresh M405 dependency receipt required")
	var config struct {
		DSN      string `json:"dsn"`
		Database string `json:"database"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "cdn_go_m405_tests", config.Database)
	require.Equal(t, "/cdn_go_m405_tests", u.Path)
	require.Contains(t, []string{"rounds", "dns", "bandwidth", "concurrent", "upgrade", "identity", "guard", "recovery", "recovery_nomembership", "precision", "reopen"}, suffix)
	name := "cdn_go_m405_" + suffix
	if create {
		db, e := sql.Open("pgx", config.DSN)
		require.NoError(t, e)
		_, e = db.ExecContext(t.Context(), "CREATE DATABASE "+name)
		require.NoError(t, e, "never reset a retained passing dataset")
		require.NoError(t, db.Close())
	}
	u.Path = "/" + name
	if !create {
		q := u.Query()
		q.Set("default_transaction_read_only", "on")
		u.RawQuery = q.Encode()
	}
	db, e := sql.Open("pgx", u.String())
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db, ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
}
func m405Migrate(t *testing.T, db *sql.DB) {
	t.Helper()
	r, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, r.Apply(t.Context(), db))
	require.NoError(t, r.Apply(t.Context(), db))
	require.NoError(t, r.Check(t.Context(), db))
}
func TestM405PostgresDomains(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T, *ent.Client, string)
	}{{"rounds", runM405Rounds}, {"dns", runM405DNSFlow}, {"bandwidth", runM405Bandwidth}} {
		t.Run(tc.name, func(t *testing.T) { db, c := m405PG(t, tc.name, true); m405Migrate(t, db); tc.run(t, c, "postgres") })
	}
}
func TestM405PostgresConcurrentResults(t *testing.T) {
	db, c := m405PG(t, "concurrent", true)
	m405Migrate(t, db)
	f := newM405(t, c, "postgres")
	a := f.assignment(t)
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := range 12 {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			request := &wire.ResultsRequest{Results: []*wire.ProbeResult{{TargetId: a.TargetId, RoundId: a.RoundId, TargetVersion: a.TargetVersion, PolicyVersion: a.PolicyVersion, AssignmentVersion: a.AssignmentVersion, Success: false, LatencyMs: 1, CheckedAt: timestamppb.New(f.now()), ErrorCode: "PROBE_FAILED"}}}
			_, e := f.repo.Results(f.ctx(), f.points[index%3].ID, request)
			errs <- e
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		require.NoError(t, e)
	}
	require.Equal(t, 3, c.MonitorResult.Query().CountX(f.ctx()))
	require.Equal(t, 1, c.MonitorRound.Query().Where(monitorround.SettledAtNotNil()).CountX(f.ctx()))
	require.Equal(t, uint32(1), f.target(t).ConsecutiveFailures)
}

func TestM405PostgresIdentityAndGuard(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T, *ent.Client, string)
	}{{"identity", runM405Identity}, {"guard", runM405Guard}} {
		t.Run(tc.name, func(t *testing.T) { db, c := m405PG(t, tc.name, true); m405Migrate(t, db); tc.run(t, c, "postgres") })
	}
}
func m405MigrationFS(t *testing.T, through string, bad bool) fstest.MapFS {
	t.Helper()
	source := fstest.MapFS{}
	var files []atlas.File
	require.NoError(t, fs.WalkDir(migrations.Files, ".", func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() || !strings.HasSuffix(name, ".sql") || name > through {
			return nil
		}
		raw, e := migrations.Files.ReadFile(name)
		if e != nil {
			return e
		}
		source[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
		return nil
	}))
	if bad {
		name := "0022_test_only_failure.sql"
		raw := []byte("CREATE TABLE cdn_m405_rollback_probe(id bigint); SELECT * FROM cdn_m405_absent;")
		source[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
	}
	h, e := atlas.NewHashFile(files)
	require.NoError(t, e)
	raw, e := h.MarshalText()
	require.NoError(t, e)
	source["atlas.sum"] = &fstest.MapFile{Data: raw}
	return source
}

func TestM405PostgresUpgradeAndRollback(t *testing.T) {
	db, _ := m405PG(t, "upgrade", true)
	prior, e := migrate.New(m405MigrationFS(t, "0020_zz", false), migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, prior.Apply(t.Context(), db))
	_, e = db.ExecContext(t.Context(), "INSERT INTO cdn_area(id,name,enabled,l2_probe_port,sort,revision,created_at,updated_at) VALUES(9007199254740993,'FAKE M405 retained',true,80,0,1,now(),now())")
	require.NoError(t, e)
	broken, e := migrate.New(m405MigrationFS(t, "0021_zz", true), migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.Error(t, broken.Apply(t.Context(), db))
	var present bool
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT to_regclass('cdn_monitor_round') IS NOT NULL").Scan(&present))
	require.False(t, present)
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT to_regclass('cdn_m405_rollback_probe') IS NOT NULL").Scan(&present))
	require.False(t, present)
	m405Migrate(t, db)
	var name string
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT name FROM cdn_area WHERE id=9007199254740993").Scan(&name))
	require.Equal(t, "FAKE M405 retained", name)
}
func TestM405RetainedPostgresReuse(t *testing.T) {
	for _, suffix := range []string{"rounds", "dns", "bandwidth", "concurrent", "upgrade", "identity", "guard", "recovery", "recovery_nomembership", "precision", "reopen"} {
		t.Run(suffix, func(t *testing.T) {
			db, c := m405PG(t, suffix, false)
			r, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
			require.NoError(t, e)
			require.NoError(t, r.Check(t.Context(), db))
			var count int
			require.NoError(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM cdn_schema_migrations").Scan(&count))
			require.Equal(t, 21, count)
			var readOnly string
			require.NoError(t, db.QueryRowContext(t.Context(), "SHOW default_transaction_read_only").Scan(&readOnly))
			require.Equal(t, "on", readOnly)
			m405RetainedScalar(t, db, `SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name LIKE 'cdn_monitor_%'`, 12)
			m405RetainedScalar(t, db, `SELECT count(*) FROM pg_indexes WHERE schemaname=current_schema() AND indexdef LIKE 'CREATE UNIQUE INDEX%' AND indexname IN ('cdn_monitor_bandwidth_node_id_key','cdn_monitor_dns_fence_outbox_id_key','cdn_monitor_install_token_token_hash_key','cdn_monitor_point_installation_id_key','cdn_monitor_point_registration_request_id_key','monitorpointgroup_point_id_group_id','monitorresult_round_id_point_id','monitorround_target_id_assignment_version_slot_start','monitortarget_node_id_node_ip_id')`, 9)
			ctx := appViewer.NewSystemViewerContext(t.Context())
			if suffix == "upgrade" {
				var name string
				require.NoError(t, db.QueryRowContext(ctx, "SELECT name FROM cdn_area WHERE id=9007199254740993").Scan(&name))
				require.Equal(t, "FAKE M405 retained", name)
				return
			}
			if suffix == "identity" {
				var count int
				require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_monitor_point WHERE installation_id IS NOT NULL AND credential_ciphertext IS NOT NULL").Scan(&count))
				require.Equal(t, 1, count)
				return
			}
			require.Greater(t, c.MonitorResult.Query().Where(monitorresult.ReceiptIn("ACCEPTED", "LATE", "INVALIDATED")).CountX(ctx), 0)
			require.Greater(t, c.MonitorRound.Query().Where(monitorround.SettledAtNotNil()).CountX(ctx), 0)
			var results, projections, distinctResults int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*),count(DISTINCT (round_id,point_id)) FROM cdn_monitor_result").Scan(&results, &distinctResults))
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_outbox WHERE type='MONITOR_PROJECT'").Scan(&projections))
			require.Equal(t, results, distinctResults)
			require.Equal(t, results, projections)
			switch suffix {
			case "rounds":
				for _, status := range []string{"JUDGED_FAILED", "INSUFFICIENT_POINTS", "INVALIDATED"} {
					var n int
					require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_monitor_round WHERE status=$1", status).Scan(&n))
					require.Positive(t, n)
				}
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_target WHERE consecutive_failures=0 AND NOT availability_paused AND NOT applied_paused", 1)
			case "concurrent":
				require.Equal(t, 3, results)
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_round WHERE settled_at IS NOT NULL", 1)
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_target WHERE consecutive_failures=1 AND NOT availability_paused", 1)
			case "dns":
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_target WHERE NOT availability_paused AND applied_paused AND pending AND consecutive_successes=2", 1)
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_dns_record_state WHERE desired_generation=readback_generation", 2)
			case "bandwidth":
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_bandwidth WHERE consecutive_threshold IS NULL AND NOT paused", 1)
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_target WHERE NOT bandwidth_paused AND bandwidth_revoked", 1)
			case "guard":
				require.Equal(t, 6, results)
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_target WHERE availability_paused AND NOT applied_paused AND pending", 1)
			case "precision":
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_bandwidth WHERE consecutive_exceeded=2 AND consecutive_recovered=0 AND NOT paused AND sample_digest LIKE 'm405-bw-v1|%'", 1)
				row := c.MonitorBandwidthState.Query().OnlyX(ctx)
				previous, e := decodeMonitorBandwidthReceipt(row)
				require.NoError(t, e)
				require.Equal(t, 1, previous.SampledAt.Nanosecond())
				require.True(t, row.SampledAt.Equal(previous.SampledAt.Truncate(time.Microsecond)))
			case "reopen":
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_setting WHERE dns_auto_switch_enabled AND enabled_at IS NOT NULL", 1)
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_target WHERE NOT availability_paused AND NOT bandwidth_paused AND NOT applied_paused AND NOT pending AND dns_status='VERIFIED'", 1)
				var insufficient int
				require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_monitor_round WHERE status='INSUFFICIENT_POINTS'").Scan(&insufficient))
				require.Positive(t, insufficient)
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_dns_record_state WHERE desired_generation=3 AND readback_generation=3 AND provider_record_id<>''", 1)
			case "recovery", "recovery_nomembership":
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_target WHERE withdrawn AND NOT availability_paused AND NOT bandwidth_paused AND NOT applied_paused AND NOT pending", 1)
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_switch_log WHERE event='CONFIGURATION_WITHDRAWN'", 1)
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_monitor_switch_log WHERE event='FAILED' AND dns_status='VERIFIED'", 1)
				m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_dns_account", 1)
				generation := 3
				if suffix == "recovery_nomembership" {
					generation = 2
				}
				var current, confirmed uint64
				var nativeID string
				require.NoError(t, db.QueryRowContext(ctx, "SELECT desired_generation,readback_generation,provider_record_id FROM cdn_dns_record_state").Scan(&current, &confirmed, &nativeID))
				require.Equal(t, uint64(generation), current)
				require.Equal(t, current, confirmed)
				if suffix == "recovery_nomembership" {
					require.Empty(t, nativeID)
					m405RetainedScalar(t, db, "SELECT count(*) FROM cdn_line_member", 0)
				} else {
					require.NotEmpty(t, nativeID)
				}
			}

		})
	}
}

func TestM405PostgresUnknownEffectWithdrawal(t *testing.T) {
	db, c := m405PG(t, "recovery", true)
	m405Migrate(t, db)
	runM405WithdrawnPolicyCase(t, c, "postgres", false)
}

func TestM405PostgresNoMembershipReceipt(t *testing.T) {
	db, c := m405PG(t, "recovery_nomembership", true)
	m405Migrate(t, db)
	runM405WithdrawnPolicyCase(t, c, "postgres", true)
}

// U-063: one new retained dataset, without replaying any earlier passed database.
func TestM405PostgresReopenAdmission(t *testing.T) {
	db, c := m405PG(t, "reopen", true)
	m405Migrate(t, db)
	f := newM405(t, c, "postgres")
	m405GateTimestampTransitions(t, f)
	m405ReopenRequiresFreshRound(t, f)
	m405SettledEvidenceSurvivesOpenRound(t, f)
	t.Log("retained reopen dataset: enabled boundary present, desired/applied/pending=false, DNS generation/readback=3, native creates/deletes=2/1; earlier insufficient evidence retained")
}

func m405RetainedScalar(t *testing.T, db *sql.DB, query string, expected int) {
	t.Helper()
	var count int
	require.NoError(t, db.QueryRowContext(t.Context(), query).Scan(&count))
	require.Equal(t, expected, count, query)
}
