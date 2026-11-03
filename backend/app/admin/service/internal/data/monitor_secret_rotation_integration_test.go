//go:build integration && m405_review

package data

import (
	"bytes"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/secretrotation"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/monitorproto"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
)

// Root provisions and migrates a fresh, dedicated loopback database. This test
// never starts services, runs migrations, truncates or resets retained datasets.
func TestM405PostgresMonitorSecretRotationAndCAS(t *testing.T) {
	path := os.Getenv("CDN_M405_SECRET_POSTGRES_DSN_FILE")
	require.NotEmpty(t, path, "explicit fresh M405 secret-rotation database required")
	raw, e := crypto.ReadPrivateFile(path, 16384)
	require.NoError(t, e)
	defer clear(raw)
	u, e := url.Parse(strings.TrimSpace(string(raw)))
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.True(t, strings.HasPrefix(u.Path, "/cdn_go_m405_secret"), "dedicated M405 database namespace required")
	db, e := sql.Open("pgx", u.String())
	if e != nil {
		t.Fatal("fresh M405 secret-rotation database configuration unavailable")
	}
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	ctx := enttest.NewSystemViewerCtx(t.Context())
	var actual string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT current_database()").Scan(&actual))
	require.Equal(t, strings.TrimPrefix(u.Path, "/"), actual)
	require.Zero(t, c.MonitorPoint.Query().CountX(ctx), "never reuse an existing M405 result corpus")
	require.Zero(t, c.SecretRotation.Query().CountX(ctx))
	runM405MonitorSecretRotation(t, c, "postgres")
	old, both, current := m208Keys(t)
	id := uint64(9007199254740997)
	before, e := old.Seal(monitorproto.CredentialAAD(id), []byte("FAKE_MONITOR_BEFORE_CONCURRENT_CHANGE"))
	require.NoError(t, e)
	require.NoError(t, m405SecretPoint(ctx, c, id).SetCredentialCiphertext(before).Exec(ctx))
	_, scope := m405SecretScope(t)
	require.NoError(t, c.SecretRotation.UpdateOneID(1).SetScope(scope).SetCursor(id-1).SetCursorKey("").SetVerifying(false).SetStatus(secretrotation.StatusRUNNING).Exec(ctx))
	repo := NewSecretRotationRepo(c, nil, "postgres")
	progress, e := repo.Status(ctx)
	require.NoError(t, e)
	concurrent, e := current.Seal(monitorproto.CredentialAAD(id), []byte("FAKE_MONITOR_NEW_CREDENTIAL_MUST_SURVIVE"))
	require.NoError(t, e)
	_, e = repo.Batch(ctx, both.ActiveKeyID(), 100, func(record biz.SecretRecord) (string, error) {
		require.Equal(t, id, record.ID)
		require.Equal(t, monitorproto.CredentialAAD(id), record.AAD)
		require.NoError(t, c.MonitorPoint.UpdateOneID(id).SetCredentialCiphertext(concurrent).Exec(ctx))
		return both.Seal(record.AAD, []byte("FAKE_MONITOR_STALE_ROTATION_SNAPSHOT"))
	})
	require.ErrorContains(t, e, "CAS_CONFLICT")
	require.Equal(t, concurrent, *c.MonitorPoint.GetX(ctx, id).CredentialCiphertext)
	after, e := repo.Status(ctx)
	require.NoError(t, e)
	require.Equal(t, progress, after)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, current))
}

// M4-05 retained-data audit: root invokes this once after stopping/restarting the
// same PG volume. PostgreSQL enforces a read-only transaction; no seeds, rotation,
// migration, metadata updates or cursor writes are reachable from this reader.
func TestM405RetainedMonitorSecrets(t *testing.T) {
	path := os.Getenv("CDN_M405_SECRET_POSTGRES_DSN_FILE")
	require.NotEmpty(t, path)
	raw, e := crypto.ReadPrivateFile(path, 16384)
	require.NoError(t, e)
	defer clear(raw)
	u, e := url.Parse(strings.TrimSpace(string(raw)))
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.True(t, strings.HasPrefix(u.Path, "/cdn_go_m405_secret"))
	db, e := sql.Open("pgx", u.String())
	if e != nil {
		t.Fatal("retained M405 secret-rotation database unavailable")
	}
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	tx, e := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	require.NoError(t, e)
	defer tx.Rollback()
	var mode, database string
	require.NoError(t, tx.QueryRowContext(t.Context(), "SHOW transaction_read_only").Scan(&mode))
	require.Equal(t, "on", mode)
	require.NoError(t, tx.QueryRowContext(t.Context(), "SELECT current_database()").Scan(&database))
	require.Equal(t, strings.TrimPrefix(u.Path, "/"), database)
	_, both, current := m208Keys(t)
	rows, e := tx.QueryContext(t.Context(), "SELECT id,name,enabled,deleted_at,credential_ciphertext FROM cdn_monitor_point ORDER BY id")
	require.NoError(t, e)
	defer rows.Close()
	var count, encrypted, deleted, nullable int
	for rows.Next() {
		var id uint64
		var name string
		var enabled bool
		var removed sql.NullTime
		var ciphertext sql.NullString
		require.NoError(t, rows.Scan(&id, &name, &enabled, &removed, &ciphertext))
		require.Equal(t, fmt.Sprintf("FAKE M405 secret point %d", id), name)
		require.Contains(t, []uint64{9007199254740993, 9007199254740994, 9007199254740995, 9007199254740996, 9007199254740997}, id)
		count++
		if removed.Valid {
			deleted++
			require.Equal(t, uint64(9007199254740994), id)
			require.False(t, enabled)
		}
		if !ciphertext.Valid {
			nullable++
			require.Equal(t, uint64(9007199254740995), id)
			continue
		}
		encrypted++
		require.True(t, current.UsesActiveKey(ciphertext.String))
		plain, e := both.Open(monitorproto.CredentialAAD(id), ciphertext.String)
		require.NoError(t, e)
		if id == 9007199254740997 {
			require.Equal(t, []byte("FAKE_MONITOR_NEW_CREDENTIAL_MUST_SURVIVE"), plain)
		} else {
			require.Equal(t, bytes.Repeat([]byte{'F'}, 32), plain)
		}
		clear(plain)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Equal(t, 5, count)
	require.Equal(t, 4, encrypted)
	require.Equal(t, 1, deleted)
	require.Equal(t, 1, nullable)
	var target, cursorKey, status string
	var scope uint32
	var cursor, scanned, rewritten uint64
	var verifying bool
	require.NoError(t, tx.QueryRowContext(t.Context(), `SELECT "target_key_id","scope","cursor","cursor_key","scanned","rewritten","verifying","status" FROM "cdn_secret_rotation" WHERE "id"=1`).Scan(&target, &scope, &cursor, &cursorKey, &scanned, &rewritten, &verifying, &status))
	_, expectedScope := m405SecretScope(t)
	require.Equal(t, both.ActiveKeyID(), target)
	require.Equal(t, expectedScope, scope)
	require.Equal(t, uint64(9007199254740996), cursor)
	require.Empty(t, cursorKey)
	// Three existing encrypted points are scanned during verification, rewrite,
	// and final verification; the later CAS-conflicted fourth row advances none.
	require.Equal(t, uint64(9), scanned)
	require.Equal(t, uint64(1), rewritten)
	require.False(t, verifying)
	require.Equal(t, "RUNNING", status)
	require.NoError(t, tx.Commit())
}
