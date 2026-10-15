package migrations

import (
	"io/fs"
	"testing"

	atlas "ariga.io/atlas/sql/migrate"
	"github.com/stretchr/testify/require"

	"cdn-go/pkg/migrate"
)

// M1-01：SQL 清单校验且不混入主控模型或 Go 源码。 / Validate SQL while excluding master models and Go sources.
func TestM101LicenseMigrationManifest(t *testing.T) {
	entries, err := fs.ReadDir(Files, ".")
	require.NoError(t, err)
	require.Len(t, entries, 3)
	require.Equal(t, "0001_initial.sql", entries[0].Name())
	require.Equal(t, "0002_email_verifications.sql", entries[1].Name())
	require.Equal(t, atlas.HashFileName, entries[2].Name())
	contents, err := Files.ReadFile("0001_initial.sql")
	require.NoError(t, err)
	require.NotContains(t, string(contents), "cdn_")
	require.Contains(t, string(contents), `"lic_idempotency_records"`)

	runner, err := migrate.New(Files, migrate.Options{Service: migrate.License})
	require.NoError(t, err)
	require.NotNil(t, runner)
}
