package appconfig

import (
	"github.com/stretchr/testify/require"
	"testing"
	"testing/fstest"
)

// M0-R1：迁移锁配置仅接受明确服务前缀和正持续时间。 / Reject unknown service prefixes and invalid lock durations before opening a database.
func TestM0R1MigrationLockConfiguration(t *testing.T) {
	source := fstest.MapFS{"atlas.sum": {Data: []byte("h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n")}}
	for _, prefix := range []string{"CDN_MASTER", "CDN_LICENSE"} {
		for _, value := range []string{"invalid", "0s", "-1s", "1ns"} {
			t.Setenv(prefix+"_MIGRATION_LOCK_TIMEOUT", value)
			_, err := MigrationRunner(prefix, source)
			require.ErrorContains(t, err, "MIGRATION_LOCK_TIMEOUT")
		}
		t.Setenv(prefix+"_MIGRATION_LOCK_TIMEOUT", "50ms")
		_, err := MigrationRunner(prefix, source)
		require.NoError(t, err)
	}
	_, err := MigrationRunner("unknown", source)
	require.Error(t, err)
}
