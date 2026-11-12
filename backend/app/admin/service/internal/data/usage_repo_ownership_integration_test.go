//go:build integration

package data

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"cdn-go/pkg/usageproto"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

type m507UsageOwnershipSource func(context.Context, *ent.Client, uint64, string, uint64, time.Time) (uint64, uint64, bool, error)

func (source m507UsageOwnershipSource) Owner(ctx context.Context, client *ent.Client, nodeID uint64, kind string, id uint64, asOf time.Time) (uint64, uint64, bool, error) {
	return source(ctx, client, nodeID, kind, id, asOf)
}

func m507FixedOwnership(userID, packageID uint64, authorized bool) m507UsageOwnershipSource {
	return func(context.Context, *ent.Client, uint64, string, uint64, time.Time) (uint64, uint64, bool, error) {
		return userID, packageID, authorized, nil
	}
}

func m507RequireStoredMinute(t *testing.T, db *sql.DB, nodeID uint64, row usageproto.Row, userID, packageID uint64) {
	t.Helper()
	resourceID, err := strconv.ParseUint(row.ResourceID, 10, 63)
	require.NoError(t, err)
	var gotUser, gotPackage sql.NullInt64
	var requests, body, transmitted uint64
	require.NoError(t, db.QueryRowContext(t.Context(), `
		SELECT user_id, user_package_id, requests, body_bytes_out, bytes_out FROM cdn_usage_minute
		WHERE node_id = $1 AND resource_type = $2 AND resource_id = $3 AND minute = $4`,
		nodeID, row.ResourceType, resourceID, time.Unix(row.Minute, 0).UTC()).
		Scan(&gotUser, &gotPackage, &requests, &body, &transmitted))
	require.Equal(t, sql.NullInt64{Int64: int64(userID), Valid: userID != 0}, gotUser)
	require.Equal(t, sql.NullInt64{Int64: int64(packageID), Valid: packageID != 0}, gotPackage)
	require.Equal(t, row.Requests, requests)
	require.Equal(t, row.BodyBytesOut, body)
	require.Equal(t, row.BytesOut, transmitted)
}

func m507RequireMinuteProjection(t *testing.T, client *ent.Client, nodeID uint64, row usageproto.Row, userID, packageID uint64, revision int64) {
	t.Helper()
	hash := sha256.Sum256([]byte(fmt.Sprintf("cdn-stat-minute:%d:%s", nodeID, row.Key())))
	projection, err := client.TelemetryDocument.Get(t.Context(), hex.EncodeToString(hash[:]))
	if packageID == 0 {
		require.True(t, ent.IsNotFound(err), "pending proof: %v", err)
		return
	}
	require.NoError(t, err)
	require.Equal(t, revision, projection.Revision)
	var doc struct {
		UserID    string `json:"user_id"`
		PackageID string `json:"user_package_id"`
		Requests  uint64 `json:"requests"`
		Body      uint64 `json:"body_bytes_out"`
		Out       uint64 `json:"bytes_out"`
	}
	require.NoError(t, json.Unmarshal(projection.Document, &doc))
	require.Equal(t, strconv.FormatUint(userID, 10), doc.UserID)
	require.Equal(t, strconv.FormatUint(packageID, 10), doc.PackageID)
	require.Equal(t, row.Requests, doc.Requests)
	require.Equal(t, row.BodyBytesOut, doc.Body)
	require.Equal(t, row.BytesOut, doc.Out)
}

// M5-07 / U-077 / R-USE-01: prove the last instant of the UTC minute, preserve
// the first owner on replacement, and retain rows with missing historical proof.
func TestM507PostgresUsageMinuteOwnership(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, runner.Apply(t.Context(), db))
	require.NoError(t, runner.Check(t.Context(), db))
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	fixture := m302Repository(t, client, "postgres")
	nodeID, err := fixture.agents.RegisterAgent(t.Context(), fixture.request(t, "U"))
	require.NoError(t, err)
	minute := fixture.now.UTC().Truncate(time.Minute).Add(-3 * time.Minute)
	newRepo := func(sources ...UsageOwnershipSource) *UsageRepo {
		return &UsageRepo{Agents: fixture.agents, Telemetry: &NodeMetricRepo{System: fixture.tasks.System}, Sources: sources}
	}

	t.Run("historical binding and fixed replacements", func(t *testing.T) {
		row := usageproto.Row{ResourceType: "site", ResourceID: "101", Minute: minute.Unix(), Requests: 1, BodyBytesOut: 40, BytesOut: 60, Status2xx: 1}
		nextMinute := minute.Add(time.Minute)
		midMinute := minute.Add(30 * time.Second)
		history := m507UsageOwnershipSource(func(_ context.Context, _ *ent.Client, node uint64, kind string, id uint64, asOf time.Time) (uint64, uint64, bool, error) {
			require.Equal(t, nodeID, node)
			require.Equal(t, "site", kind)
			require.EqualValues(t, 101, id)
			require.Same(t, time.UTC, asOf.Location())
			require.Equal(t, nextMinute.Add(-time.Microsecond), asOf)
			switch {
			case asOf.Before(midMinute):
				return 701, 801, true, nil
			case asOf.Before(nextMinute):
				return 702, 802, true, nil
			default:
				return 703, 803, true, nil
			}
		})
		repo := newRepo(history)
		require.NoError(t, repo.StoreUsage(t.Context(), nodeID, []usageproto.Row{row}))
		m507RequireStoredMinute(t, db, nodeID, row, 702, 802)
		m507RequireMinuteProjection(t, client, nodeID, row, 702, 802, 1)

		repo.Sources = []UsageOwnershipSource{m507FixedOwnership(703, 803, true)}
		row.Requests, row.BodyBytesOut, row.BytesOut = 2, 60, 90
		require.NoError(t, repo.StoreUsage(t.Context(), nodeID, []usageproto.Row{row}))
		m507RequireStoredMinute(t, db, nodeID, row, 702, 802)
		m507RequireMinuteProjection(t, client, nodeID, row, 702, 802, 2)

		repo.Sources = []UsageOwnershipSource{m507FixedOwnership(0, 0, true)}
		row.BodyBytesOut = 30
		require.NoError(t, repo.StoreUsage(t.Context(), nodeID, []usageproto.Row{row}))
		m507RequireStoredMinute(t, db, nodeID, row, 702, 802)
		m507RequireMinuteProjection(t, client, nodeID, row, 702, 802, 3)
		jobs := client.Outbox.Query().Where(outbox.TypeEQ(biz.TelemetryTask)).CountX(t.Context())
		require.NoError(t, repo.StoreUsage(t.Context(), nodeID, []usageproto.Row{row}))
		m507RequireMinuteProjection(t, client, nodeID, row, 702, 802, 3)
		require.Equal(t, jobs, client.Outbox.Query().Where(outbox.TypeEQ(biz.TelemetryTask)).CountX(t.Context()))

		repo.Sources = []UsageOwnershipSource{m507FixedOwnership(703, 803, false)}
		denied := row
		denied.BodyBytesOut = 1
		require.Equal(t, "AGENT_INVALID_REQUEST", kerrors.Reason(repo.StoreUsage(t.Context(), nodeID, []usageproto.Row{denied})))
		m507RequireStoredMinute(t, db, nodeID, row, 702, 802)
		m507RequireMinuteProjection(t, client, nodeID, row, 702, 802, 3)
	})

	t.Run("pending report and historic backfill", func(t *testing.T) {
		row := usageproto.Row{ResourceType: "site", ResourceID: "201", Minute: minute.Unix(), Requests: 1, BodyBytesOut: 8, BytesOut: 10}
		repo := newRepo(m507FixedOwnership(0, 0, true))
		jobs := client.Outbox.Query().Where(outbox.TypeEQ(biz.TelemetryTask)).CountX(t.Context())
		require.NoError(t, repo.StoreUsage(t.Context(), nodeID, []usageproto.Row{row}))
		m507RequireStoredMinute(t, db, nodeID, row, 0, 0)
		m507RequireMinuteProjection(t, client, nodeID, row, 0, 0, 0)
		require.Equal(t, jobs, client.Outbox.Query().Where(outbox.TypeEQ(biz.TelemetryTask)).CountX(t.Context()))
		repo.Sources = []UsageOwnershipSource{m507FixedOwnership(704, 804, true)}
		row.BodyBytesOut = 7
		require.NoError(t, repo.StoreUsage(t.Context(), nodeID, []usageproto.Row{row}))
		m507RequireStoredMinute(t, db, nodeID, row, 704, 804)
		m507RequireMinuteProjection(t, client, nodeID, row, 704, 804, 1)

		legacyMinute := minute.Add(-48 * time.Hour)
		legacy := usageproto.Row{ResourceType: "stream", ResourceID: "202", Minute: legacyMinute.Unix(), Requests: 2, BodyBytesOut: 18, BytesOut: 24}
		_, err := db.ExecContext(t.Context(), `
			INSERT INTO cdn_usage_minute (node_id, resource_type, resource_id, minute, requests, body_bytes_out, bytes_out)
			VALUES ($1, 'stream', 202, $2, 2, 18, 24)`, nodeID, legacyMinute)
		require.NoError(t, err)
		backfill := func() (changed bool, err error) {
			err = fixture.agents.transaction(t.Context(), func(ctx context.Context, tx *ent.Tx) error {
				// The key represents the same UTC minute when supplied in another zone.
				changed, err = repo.BackfillMinuteOwnershipTx(ctx, tx, nodeID, "stream", 202, legacyMinute.In(time.FixedZone("TEST ONLY UTC+8", 8*60*60)))
				return err
			})
			return changed, err
		}
		repo.Sources = []UsageOwnershipSource{m507FixedOwnership(704, 804, false)}
		changed, err := backfill()
		require.Equal(t, "AGENT_INVALID_REQUEST", kerrors.Reason(err))
		require.False(t, changed)
		repo.Sources = []UsageOwnershipSource{m507FixedOwnership(0, 0, true)}
		changed, err = backfill()
		require.NoError(t, err)
		require.False(t, changed)
		m507RequireStoredMinute(t, db, nodeID, legacy, 0, 0)
		m507RequireMinuteProjection(t, client, nodeID, legacy, 0, 0, 0)
		repo.Sources = []UsageOwnershipSource{m507UsageOwnershipSource(func(_ context.Context, _ *ent.Client, node uint64, kind string, id uint64, asOf time.Time) (uint64, uint64, bool, error) {
			require.Equal(t, nodeID, node)
			require.Equal(t, "stream", kind)
			require.EqualValues(t, 202, id)
			require.Equal(t, legacyMinute.Add(time.Minute-time.Microsecond), asOf)
			return 705, 805, true, nil
		})}
		changed, err = backfill()
		require.NoError(t, err)
		require.True(t, changed)
		m507RequireStoredMinute(t, db, nodeID, legacy, 705, 805)
		m507RequireMinuteProjection(t, client, nodeID, legacy, 705, 805, 1)
		repo.Sources = []UsageOwnershipSource{m507FixedOwnership(704, 804, true)}
		changed, err = backfill()
		require.NoError(t, err)
		require.False(t, changed)
		m507RequireStoredMinute(t, db, nodeID, legacy, 705, 805)
		m507RequireMinuteProjection(t, client, nodeID, legacy, 705, 805, 1)
	})

	t.Run("closed and invalid sources", func(t *testing.T) {
		row := usageproto.Row{ResourceType: "site", ResourceID: "301", Minute: minute.Unix(), Requests: 1}
		cases := []struct {
			name    string
			sources []UsageOwnershipSource
		}{
			{name: "no source"},
			{name: "denied with IDs", sources: []UsageOwnershipSource{m507FixedOwnership(701, 801, false)}},
			{name: "partial user", sources: []UsageOwnershipSource{m507FixedOwnership(701, 0, true)}},
			{name: "partial package", sources: []UsageOwnershipSource{m507FixedOwnership(0, 801, true)}},
			{name: "oversized user", sources: []UsageOwnershipSource{m507FixedOwnership(math.MaxInt64+1, 801, true)}},
			{name: "oversized package", sources: []UsageOwnershipSource{m507FixedOwnership(701, math.MaxInt64+1, true)}},
			{name: "overlapping authorization", sources: []UsageOwnershipSource{m507FixedOwnership(0, 0, true), m507FixedOwnership(701, 801, true)}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				require.Equal(t, "AGENT_INVALID_REQUEST", kerrors.Reason(newRepo(tc.sources...).StoreUsage(t.Context(), nodeID, []usageproto.Row{row})))
			})
		}
		denied := row
		denied.ResourceID = "302"
		authorizeBatch := m507UsageOwnershipSource(func(ctx context.Context, tx *ent.Client, _ uint64, _ string, id uint64, _ time.Time) (uint64, uint64, bool, error) {
			if id == 301 {
				return 701, 801, true, nil
			}
			// Read through the report transaction to detect a tentative earlier write.
			rows, err := tx.QueryContext(ctx, "SELECT EXISTS (SELECT 1 FROM cdn_usage_minute WHERE resource_id = 301)")
			require.NoError(t, err)
			defer func() { require.NoError(t, rows.Close()) }()
			require.True(t, rows.Next())
			var earlier bool
			require.NoError(t, rows.Scan(&earlier))
			require.False(t, earlier)
			return 0, 0, false, nil
		})
		require.Equal(t, "AGENT_INVALID_REQUEST", kerrors.Reason(newRepo(authorizeBatch).StoreUsage(t.Context(), nodeID, []usageproto.Row{row, denied})))
		var count int
		require.NoError(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM cdn_usage_minute WHERE resource_id IN (301, 302)").Scan(&count))
		require.Zero(t, count)
		m507RequireMinuteProjection(t, client, nodeID, row, 0, 0, 0)
		m507RequireMinuteProjection(t, client, nodeID, denied, 0, 0, 0)
	})
}
