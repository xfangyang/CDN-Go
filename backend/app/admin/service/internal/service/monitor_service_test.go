package service

import (
	"cdn-go/app/admin/service/internal/biz"
	"github.com/stretchr/testify/require"
	"testing"
)

// R-LIC-05/U-063: direct BFF calls cannot bypass business gating, including signing new installation tokens.
func TestM405MonitorServiceWriteGates(t *testing.T) {
	point, group, policy, settings, bandwidth := NewMonitorPointService(nil), NewMonitorGroupService(nil), NewMonitorPolicyService(nil), NewMonitorSettingsService(nil), NewMonitorBandwidthService(nil)
	checker := &m404DeniedChecker{}
	ApplyLicenseGuard(checker, point, group, policy, settings, bandwidth)
	calls := []func() error{
		func() error { _, e := point.Create(t.Context(), nil); return e }, func() error { _, e := point.Update(t.Context(), nil); return e }, func() error { _, e := point.Delete(t.Context(), nil); return e }, func() error { _, e := point.Installation(t.Context(), nil); return e },
		func() error { _, e := group.Create(t.Context(), nil); return e }, func() error { _, e := group.Update(t.Context(), nil); return e }, func() error { _, e := group.Delete(t.Context(), nil); return e },
		func() error { _, e := policy.Create(t.Context(), nil); return e }, func() error { _, e := policy.Update(t.Context(), nil); return e }, func() error { _, e := policy.Delete(t.Context(), nil); return e },
		func() error { _, e := settings.Update(t.Context(), nil); return e }, func() error { _, e := bandwidth.Update(t.Context(), nil); return e },
	}
	for _, call := range calls {
		require.True(t, biz.IsLicenseReadOnly(call()))
	}
	require.Equal(t, len(calls), checker.calls)
}
