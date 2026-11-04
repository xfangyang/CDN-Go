//go:build integration

package main

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"testing"

	atlas "ariga.io/atlas/sql/migrate"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"github.com/stretchr/testify/require"
)

type masterMigrationHistoryRow struct {
	Position int64
	Name     string
	Checksum string
}

// Compare the full current history while each upgrade test keeps its fixed
// historical starting point and data assertions. / M4-06：精确核验当前完整迁移集合。
func assertCurrentMasterMigrationHistory(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	// Reuse the runner's strict filename/manifest/SQL validation before deriving expectations.
	_, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	files := []atlas.File{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		require.True(t, entry.Type().IsRegular(), "migration SQL must be a regular embedded file")
		raw, err := migrations.Files.ReadFile(entry.Name())
		require.NoError(t, err)
		files = append(files, atlas.NewLocalFile(entry.Name(), raw))
	}
	require.NotEmpty(t, files)
	checksums, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	require.Len(t, checksums, len(files))
	expected := make([]masterMigrationHistoryRow, 0, len(files))
	for index, file := range files {
		require.Equal(t, file.Name(), checksums[index].N)
		expected = append(expected, masterMigrationHistoryRow{Position: int64(index + 1), Name: file.Name(), Checksum: checksums[index].H})
	}
	rows, err := db.QueryContext(ctx, "SELECT position,name,checksum FROM public.cdn_schema_migrations ORDER BY position")
	require.NoError(t, err)
	defer rows.Close()
	actual := []masterMigrationHistoryRow{}
	for rows.Next() {
		var row masterMigrationHistoryRow
		require.NoError(t, rows.Scan(&row.Position, &row.Name, &row.Checksum))
		actual = append(actual, row)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Len(t, actual, len(expected), "every current embedded SQL migration must be applied exactly once")
	require.Equal(t, expected, actual, "migration positions, ordered filenames and checksums must match the complete current manifest")
}
