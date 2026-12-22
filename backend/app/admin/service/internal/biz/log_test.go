package biz

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
)

// M8-04: ranges, pages, conditions and permissions of the log pages.
func TestLogRules(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 500, time.UTC)
	// R-STAT-07: a quick range ends now; a custom one needs both ends in order.
	w, err := ResolveLogWindow("H6", nil, nil, now)
	require.NoError(t, err)
	require.Equal(t, 6*time.Hour, w.To.Sub(w.From))
	require.True(t, w.To.After(now))
	from, to := now.Add(-time.Hour), now
	for _, bad := range []struct {
		name     string
		from, to *time.Time
	}{{"CUSTOM", nil, &to}, {"CUSTOM", &to, &from}, {"YEAR", &from, &to}} {
		_, err = ResolveLogWindow(bad.name, bad.from, bad.to, now)
		require.Error(t, err)
	}

	offset, size, err := LogPage(3, 50)
	require.NoError(t, err)
	require.Equal(t, [2]int{100, 50}, [2]int{offset, size})
	_, _, err = LogPage(101, 100)
	require.Error(t, err)

	c, err := NewLogConditions(LogKindAccess, map[string]string{"host": " a.example.test ", "status": "0", "attack_type": "sqli", "client_ip": "203.0.113.0/24"})
	require.NoError(t, err)
	require.Equal(t, LogConditions{"host": "a.example.test", "client_ip": "203.0.113.0/24"}, c)
	for kind, given := range map[string]map[string]string{LogKindAccess: {"dimension": "IP"}, LogKindWAF: {"action": "drop"}, LogKindStream: {"port": "70000"}, "OTHER": {}} {
		_, err = NewLogConditions(kind, given)
		require.Error(t, err, kind)
	}

	// R-ES-01, R-STAT-08: viewing does not give downloading, and a portal only takes its own accounts.
	viewOnly := PortalAccess{Account: &pb.MasterAccount{Id: 2, UserType: "CUSTOMER"}, Codes: []string{"cdn:my-access-log:view"}}
	v, err := LogUsecase{}.Viewer(viewOnly, false, false)
	require.NoError(t, err)
	id, all, err := v.Narrow(9).Filter()
	require.NoError(t, err)
	require.Equal(t, uint64(2), id)
	require.False(t, all)
	_, err = LogUsecase{}.Viewer(viewOnly, false, true)
	require.Error(t, err)
	_, err = LogUsecase{}.Viewer(viewOnly, true, false)
	require.Error(t, err)
}
