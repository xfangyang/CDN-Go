//go:build integration

package migrations

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"cdn-go/pkg/migrate"

	atlas "ariga.io/atlas/sql/migrate"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
)

// prefix is the migration set a released version shipped.
func prefix(t *testing.T, count int) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	var list []atlas.File
	for _, name := range files(t)[:count] {
		data, err := Files.ReadFile(name)
		require.NoError(t, err)
		out[name] = &fstest.MapFile{Data: data}
		list = append(list, atlas.NewLocalFile(name, data))
	}
	sum, err := atlas.NewHashFile(list)
	require.NoError(t, err)
	raw, err := sum.MarshalText()
	require.NoError(t, err)
	out[atlas.HashFileName] = &fstest.MapFile{Data: raw}
	return out
}

func database(t *testing.T) *sql.DB {
	t.Helper()
	admin := os.Getenv("CDN_TEST_POSTGRES_ADMIN_URL")
	require.NotEmpty(t, admin, "CDN_TEST_POSTGRES_ADMIN_URL is required")
	root, err := sql.Open("pgx", admin)
	require.NoError(t, err)
	name := "cdn_m902_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	_, err = root.Exec("CREATE DATABASE " + name)
	require.NoError(t, err)
	address, err := url.Parse(admin)
	require.NoError(t, err)
	address.Path = "/" + name
	db, err := sql.Open("pgx", address.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
		_, err := root.Exec("DROP DATABASE " + name + " WITH (FORCE)")
		require.NoError(t, err)
		require.NoError(t, root.Close())
	})
	return db
}

// M9-02 / §15.4: every migration runs on top of the previous release's database,
// and the previous program refuses the upgraded one, so a rollback must restore.
func TestM902UpgradeFromPreviousRelease(t *testing.T) {
	records := releases(t)
	previous := records[len(records)-1]
	options := migrate.Options{Service: migrate.Master, LockTimeout: 5 * time.Second}
	old, err := migrate.New(prefix(t, previous.count), options)
	require.NoError(t, err)
	current, err := migrate.New(Files, options)
	require.NoError(t, err)
	db, ctx := database(t), context.Background()
	require.NoError(t, old.Apply(ctx, db))
	require.NoError(t, current.Apply(ctx, db))
	require.NoError(t, current.Check(ctx, db))
	if previous.count < len(files(t)) {
		require.Error(t, old.Check(ctx, db))
	}
}
