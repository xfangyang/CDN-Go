//go:build integration

package esx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// M5-09 / R-ES-01 / U-077: real TSDS revision selection and UTC-minute cursor.
func TestM509PackageUsageESLatestAtOccurrenceOwner(t *testing.T) {
	path := os.Getenv("CDN_M509_ES_CONFIG")
	if path == "" {
		t.Skip("CDN_M509_ES_CONFIG is required for the isolated Elasticsearch fixture")
	}
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var fixture struct {
		URL, Username  string
		CAFile         string `json:"ca_file"`
		MasterPassword string `json:"master_password"`
	}
	require.NoError(t, json.Unmarshal(raw, &fixture))
	clear(raw)
	client, err := New(Config{URL: fixture.URL, CAFile: fixture.CAFile, Username: fixture.Username, Password: fixture.MasterPassword})
	require.NoError(t, err)
	t.Cleanup(client.Close)

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	require.NoError(t, client.Ensure(ctx))
	now := time.Now().UTC()
	owner := uint64(now.UnixNano())
	pkg := owner + 10
	end := now.Truncate(time.Minute)
	newer, older := end.Add(-time.Minute), end.Add(-2*time.Minute)
	write := func(resource string, at time.Time, revision int64, owner, pkg, bytes uint64) string {
		t.Helper()
		sum := sha256.Sum256([]byte("TEST_ONLY_M509_" + strconv.FormatUint(pkg, 10) + "_" + resource))
		id := hex.EncodeToString(sum[:])
		document, err := json.Marshal(map[string]any{
			"@timestamp": at.Format(time.RFC3339), "node_id": "TEST_ONLY_M509_ES", "user_id": strconv.FormatUint(owner, 10),
			"user_package_id": strconv.FormatUint(pkg, 10), "bytes_out": bytes, "body_bytes_out": uint64(0),
		})
		require.NoError(t, err)
		require.NoError(t, client.Write(ctx, "cdn-stat-minute", id, revision, document))
		return id
	}
	latestID := write("new", newer, 1, owner, pkg, 600)
	require.Equal(t, latestID, write("new", newer, 2, owner, pkg, 1200))
	oldID := write("old", older, 1, owner, pkg, 0)
	write("other_owner", newer, 1, owner+1, pkg, 5000)
	write("other_package", newer, 1, owner, pkg+1, 8000)

	page, err := client.LatestPackageUsagePage(ctx, owner, pkg, older, end, nil)
	require.NoError(t, err)
	require.Len(t, page.Documents, 2)
	for index, want := range []struct {
		id       string
		revision uint64
		bytes    uint64
	}{{latestID, 2, 1200}, {oldID, 1, 0}} {
		var got struct {
			ID       string `json:"document_id"`
			Revision uint64 `json:"revision"`
			Bytes    uint64 `json:"bytes_out"`
		}
		require.NoError(t, json.Unmarshal(page.Documents[index], &got))
		require.Equal(t, want.id, got.ID)
		require.Equal(t, want.revision, got.Revision)
		require.Equal(t, want.bytes, got.Bytes)
	}
	next, err := client.LatestPackageUsagePage(ctx, owner, pkg, older, end, &PackageUsageCursor{MinuteMillis: newer.UnixMilli(), DocumentID: latestID})
	require.NoError(t, err)
	require.Len(t, next.Documents, 1)
	require.JSONEq(t, string(page.Documents[1]), string(next.Documents[0]))
}
