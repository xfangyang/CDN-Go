package biz

import (
	"cdn-go/pkg/licenseproto"
	"context"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func m206Grant(now time.Time) licenseproto.Grant {
	return licenseproto.Grant{Schema: "v1", LicenseID: 1, CustomerName: "TEST ONLY", DeploymentID: "12345678-1234-4234-8234-123456789abc", BoundIP: "192.0.2.1", MachineCodeHash: strings.Repeat("a", 64), NodeLimit: 1, Features: []string{}, ValidFrom: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), GraceDays: 7, OfflineLeaseUntil: now.Add(72 * time.Hour).Format(time.RFC3339), IssuedAt: now.Format(time.RFC3339), BindingGeneration: 1}
}
func TestM206Modes_R_LIC_04_U023(t *testing.T) {
	now := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	g := m206Grant(now)
	for _, row := range []struct {
		name         string
		elapsed      time.Duration
		change       func(*licenseproto.Grant)
		mode, reason string
	}{
		{"full", 0, nil, LicenseFull, ""},
		{"expires boundary", time.Hour, nil, LicenseWarning, "LICENSE_COMMERCIAL_GRACE"},
		{"before expiry", time.Hour - time.Nanosecond, nil, LicenseFull, ""},
		{"grace boundary", 169 * time.Hour, func(g *licenseproto.Grant) { g.OfflineLeaseUntil = now.Add(200 * time.Hour).Format(time.RFC3339) }, LicenseReadOnly, "LICENSE_EXPIRED"},
		{"before grace", 169*time.Hour - time.Nanosecond, func(g *licenseproto.Grant) { g.OfflineLeaseUntil = now.Add(200 * time.Hour).Format(time.RFC3339) }, LicenseWarning, "LICENSE_COMMERCIAL_GRACE"},
		{"lease boundary", 72 * time.Hour, nil, LicenseReadOnly, "LICENSE_LEASE_EXPIRED"},
		{"lease 24h exact", 0, func(g *licenseproto.Grant) { g.OfflineLeaseUntil = now.Add(24 * time.Hour).Format(time.RFC3339) }, LicenseFull, ""},
		{"lease under24h", time.Nanosecond, func(g *licenseproto.Grant) { g.OfflineLeaseUntil = now.Add(24 * time.Hour).Format(time.RFC3339) }, LicenseWarning, "LICENSE_LEASE_WARNING"},
		{"zero grace", time.Hour, func(g *licenseproto.Grant) { g.GraceDays = 0 }, LicenseReadOnly, "LICENSE_EXPIRED"},
		{"invalid", 0, func(g *licenseproto.Grant) { g.NodeLimit = 0 }, LicenseReadOnly, "LICENSE_GRANT_INVALID"},
	} {
		t.Run(row.name, func(t *testing.T) {
			value := g
			if row.change != nil {
				row.change(&value)
			}
			m := EvaluateLicense(LicenseState{Grant: &value}, now.Add(row.elapsed))
			require.Equal(t, row.mode, m.Mode)
			require.Equal(t, row.reason, m.Reason)
			require.Equal(t, m.Mode == LicenseFull || m.Mode == LicenseWarning, m.Writable())
		})
	}
	require.Equal(t, LicenseUnactivated, EvaluateLicense(LicenseState{}, now).Mode)
	for _, delta := range []time.Duration{time.Minute, 5 * time.Minute, 5*time.Minute + time.Nanosecond} {
		m := EvaluateLicense(LicenseState{Grant: &g, LastTrusted: now}, now.Add(-delta))
		require.Equal(t, delta <= ClockRollbackTolerance, m.Writable())
		require.Equal(t, now, m.EffectiveTime)
	}
	s := LicenseState{Grant: &g, LastTrusted: now}
	for i := 1; i <= 6; i++ {
		m := EvaluateLicense(s, now.Add(-time.Duration(i)*time.Minute))
		s.LastTrusted = m.EffectiveTime
		if i <= 5 {
			require.True(t, m.Writable())
		} else {
			require.Equal(t, "LICENSE_CLOCK_ROLLBACK", m.Reason)
		}
	}
	for _, reason := range []string{"SUSPENDED", "REVOKED", "IP_MISMATCH", "MACHINE_MISMATCH", "EXPIRED", "LICENSE_SIGNATURE_INVALID", "LICENSE_CLOCK_ROLLBACK"} {
		require.Equal(t, LicenseReadOnly, EvaluateLicense(LicenseState{Grant: &g, Blocked: reason}, now.Add(time.Minute)).Mode)
	}
	// A tolerated rollback cannot re-enable an already expired lease.
	g.OfflineLeaseUntil = now.Add(time.Hour).Format(time.RFC3339)
	m := EvaluateLicense(LicenseState{Grant: &g, LastTrusted: now.Add(time.Hour)}, now.Add(time.Hour-5*time.Minute))
	require.Equal(t, "LICENSE_LEASE_EXPIRED", m.Reason)
	require.NoError(t, GuardBusiness(context.Background(), nil))
	require.True(t, IsLicenseReadOnly(LicenseDenied()))
}
