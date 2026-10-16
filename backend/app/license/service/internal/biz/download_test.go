package biz

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// M1-07/U-018: a pending target replaces, never supplements, the old download IP.
func TestM107DownloadIPAndState(t *testing.T) {
	b := &BindingState{IP: "192.0.2.1"}
	for _, step := range []struct{ pending, want string }{{"", "192.0.2.1"}, {"192.0.2.2", "192.0.2.2"}, {"192.0.2.3", "192.0.2.3"}, {"192.0.2.1", "192.0.2.1"}} {
		b.PendingIP = step.pending
		require.Equal(t, step.want, DownloadIP(b))
		require.Equal(t, "192.0.2.1", b.IP)
		require.Equal(t, step.pending, b.PendingIP)
	}
	now := time.Now().UTC()
	end := now.Add(-24 * time.Hour)
	l := &LicenseState{Status: "ACTIVE", ValidFrom: &now, ExpiresAt: &end, GraceDays: 7, Generation: 1}
	require.True(t, ValidDownloadLicense(l, now))
	require.False(t, ValidDownloadLicense(l, end.AddDate(0, 0, 7)))
	for _, status := range []string{"SUSPENDED", "REVOKED", "UNKNOWN"} {
		l.Status = status
		require.False(t, ValidDownloadLicense(l, now))
	}
	l.Status = "ACTIVE"
	a := &ActivationState{Generation: 2, Purpose: "REBIND", ExpiresAt: now.Add(time.Minute)}
	require.True(t, ValidDownloadCode(l, a, false, now))
	require.False(t, ValidDownloadCode(l, a, true, now))
	require.False(t, ValidDownloadCode(l, a, false, a.ExpiresAt))
	a.Consumed = true
	require.False(t, ValidDownloadCode(l, a, false, now))
	a.Consumed = false
	a.Revoked = true
	require.False(t, ValidDownloadCode(l, a, false, now))
	a.Revoked = false
	a.Generation = 1
	require.False(t, ValidDownloadCode(l, a, false, now))
}

// M1-07：客户可直接粘贴商店领取页展示的码，身份仍按同一 24 位原码哈希判定。 / Display grouping never changes code identity.
func TestM107DownloadCodeDisplay(t *testing.T) {
	const code = "TESTONLYM107DOWNLOAD0001"
	for _, raw := range []string{code, "TESTON-LYM107-DOWNLO-AD0001", "TEST-ONLY-M107-DOWN-LOAD-0001"} {
		normalized, err := normalizeDownloadCode(raw)
		require.NoError(t, err)
		require.Equal(t, code, normalized)
	}
	for _, raw := range []string{"TESTON--LYM107-DOWNLO-AD0001", "TESTONLYM107DOWNLOAD0001-", "teston-lym107-downlo-ad0001"} {
		_, err := normalizeDownloadCode(raw)
		require.Error(t, err)
	}
}
