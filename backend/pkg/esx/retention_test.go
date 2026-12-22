package esx

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// M8-01 / U-036: only a filled-in, sensible number of days ever leads to deletion.
func TestM801RetentionFromSettings(t *testing.T) {
	require.Equal(t, Retention{}, RetentionFromSettings(map[string]any{}))
	require.Equal(t, Retention{}, RetentionFromSettings(map[string]any{"accessLogDays": "7", "wafLogDays": float64(0), "nodeMonitorDays": 1.5, "minuteStatsDays": float64(1e9)}))
	require.Equal(t, Retention{AccessLogDays: 7, WAFLogDays: 30, NodeMonitorDays: 31, MinuteStatsDays: 90},
		RetentionFromSettings(map[string]any{"accessLogDays": float64(7), "wafLogDays": float64(30), "nodeMonitorDays": float64(31), "minuteStatsDays": float64(90), "banHistoryDays": float64(3)}))
	_, deletes := retentionPolicy(0)["policy"].(map[string]any)["phases"].(map[string]any)["delete"]
	require.False(t, deletes)
}
