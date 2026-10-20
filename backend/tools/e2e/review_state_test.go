package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestM208ReviewDatabaseStateSurvivesCleanupWithoutSavingOperatorSecrets(t *testing.T) {
	dir := t.TempDir()
	f := &fixture{temp: filepath.Join(dir, "retained"), runtime: filepath.Join(dir, "runtime.json"), lock: filepath.Join(dir, "run.lock"), preserveDatabases: true}
	require.NoError(t, os.Mkdir(f.temp, 0700))
	require.NoError(t, os.Mkdir(f.lock, 0700))
	require.NoError(t, os.WriteFile(f.runtime, []byte(`{"testOnly":true}`), 0600))
	f.recordReviewService("master api", f.temp, []string{"CDN_MASTER_KEYS_FILE=/test-only/keys.json", "OPERATOR_SECRET=TEST-ONLY-MUST-NOT-BE-SAVED"}, "/test-only/cdn-master", []string{"api", "--conf", "/test-only/configs"})
	f.recordReviewService("unrelated tool", f.temp, nil, "/test-only/vite", nil)
	require.NoError(t, f.cleanup())
	raw, err := os.ReadFile(filepath.Join(f.temp, "reuse.json"))
	require.NoError(t, err)
	require.NotContains(t, string(raw), "TEST-ONLY-MUST-NOT-BE-SAVED")
	var state struct {
		Services map[string]reviewService `json:"services"`
	}
	require.NoError(t, json.Unmarshal(raw, &state))
	require.Len(t, state.Services, 1)
	require.Equal(t, "/test-only/keys.json", state.Services["master api"].Environment["CDN_MASTER_KEYS_FILE"])
	info, err := os.Stat(filepath.Join(f.temp, "reuse.json"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	_, err = os.Stat(filepath.Join(f.temp, "runtime.json"))
	require.NoError(t, err)
	for _, path := range []string{f.runtime, f.lock} {
		_, err = os.Stat(path)
		require.True(t, os.IsNotExist(err))
	}
}
