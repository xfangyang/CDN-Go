package migrations

import (
	"io/fs"
	"strings"
	"testing"

	atlasMigrate "ariga.io/atlas/sql/migrate"
	"github.com/stretchr/testify/require"

	entMigrate "cdn-go/app/admin/service/internal/data/ent/migrate"
)

// M0-05：内嵌包必须含完整 Ent 基线、合法校验和且无 SQL 种子。 / The embedded package contains the full Ent baseline and valid checksums without SQL seeds.
func TestEmbeddedBaseline(t *testing.T) {
	dir := new(atlasMigrate.MemDir)
	entries, err := fs.ReadDir(Files, ".")
	require.NoError(t, err)
	var fullHistory strings.Builder
	for _, entry := range entries {
		content, readErr := Files.ReadFile(entry.Name())
		require.NoError(t, readErr)
		require.NoError(t, dir.WriteFile(entry.Name(), content))
		if strings.HasSuffix(entry.Name(), ".sql") {
			fullHistory.Write(content)
		}
	}
	require.NoError(t, atlasMigrate.Validate(dir))
	baseline, err := Files.ReadFile("0001_initial.sql")
	require.NoError(t, err)
	sql := string(baseline)
	for _, table := range entMigrate.Tables {
		require.Contains(t, fullHistory.String(), `CREATE TABLE "`+table.Name+`"`)
	}
	require.NotContains(t, strings.ToUpper(sql), "INSERT INTO")
	require.Contains(t, sql, `CREATE TABLE "cdn_idempotency_records"`)
	require.NotContains(t, sql, "scheduler_state")
	require.NotContains(t, sql, "task_reconciler")
}
