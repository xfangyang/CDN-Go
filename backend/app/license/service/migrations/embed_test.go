package migrations

import (
	"io/fs"
	"testing"

	atlas "ariga.io/atlas/sql/migrate"
	"github.com/stretchr/testify/require"

	"cdn-go/pkg/migrate"
)

// M0-06 的空清单必须合法且不能混入主控模型或 Go 源码。 / The M0-06 empty manifest must be valid and contain neither master models nor Go source.
func TestM006EmptyMigrationManifest(t *testing.T) {
	entries, err := fs.ReadDir(Files, ".")
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, atlas.HashFileName, entries[0].Name())

	expected, err := atlas.NewHashFile(nil)
	require.NoError(t, err)
	rawExpected, err := expected.MarshalText()
	require.NoError(t, err)
	rawActual, err := Files.ReadFile(atlas.HashFileName)
	require.NoError(t, err)
	require.Equal(t, rawExpected, rawActual)

	runner, err := migrate.New(Files, migrate.Options{Service: migrate.License})
	require.NoError(t, err)
	require.NotNil(t, runner)
}
