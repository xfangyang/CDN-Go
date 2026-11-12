package data

import (
	"encoding/json"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"

	"github.com/stretchr/testify/require"
)

// U-088: a terminal switch still needs an administrator after renewal.
// The recorded pause stays available for restart and the expired term gates retry.
func TestM512SwitchHistoryRetryAfterRenewal(t *testing.T) {
	now := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	pause := now.Add(-time.Hour)
	repo := &PackageChangeRepo{purchase: &PackagePurchaseRepo{nodes: &NodeRepo{Now: func() time.Time { return now }}}}
	row := &ent.PackageChange{
		Status: packagechange.StatusFAILED, SwitchGeneration: 1, SwitchPausedAt: &pause,
		LastError: "PACKAGE_SWITCH_RETRY_DEADLINE", SwitchStateJSON: json.RawMessage(`{"phase":"PUBLISHING"}`),
		Edges: ent.PackageChangeEdges{UserPackage: &ent.UserPackage{ExpiresAt: pause}},
	}
	expired := repo.PackageChangeHistoryDTO(row, true)
	require.True(t, expired.Paused)
	require.False(t, expired.Retryable)

	row.Edges.UserPackage.ExpiresAt = now.Add(time.Hour)
	admin := repo.PackageChangeHistoryDTO(row, true)
	require.False(t, admin.Paused)
	require.True(t, admin.Retryable)
	require.Equal(t, "PUBLISHING", admin.Phase)
	require.Equal(t, row.LastError, admin.FailureCode)

	customer := repo.PackageChangeHistoryDTO(row, false)
	require.Equal(t, "FAILED", customer.Status)
	require.False(t, customer.Paused)
	require.False(t, customer.Retryable)
	require.Empty(t, customer.Phase)
	require.Empty(t, customer.FailureCode)
}
