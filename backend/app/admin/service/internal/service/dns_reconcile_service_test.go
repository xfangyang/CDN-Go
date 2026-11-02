package service

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"context"
	"github.com/stretchr/testify/require"
	"testing"
)

type m404DeniedChecker struct{ calls int }

func (c *m404DeniedChecker) CheckWrite(context.Context) error { c.calls++; return biz.LicenseDenied() }

// M4-04/R-LIC-05: direct service calls cannot bypass the same business gate as HTTP.
func TestM404ReconcileServiceLicenseGate(t *testing.T) {
	s := NewDNSReconcileService(nil)
	checker := &m404DeniedChecker{}
	ApplyLicenseGuard(checker, s)
	_, e := s.Apply(t.Context(), &pb.ApplyDNSReconcileRequest{Confirmed: true})
	require.True(t, biz.IsLicenseReadOnly(e))
	_, e = s.Retry(t.Context(), &pb.RetryDNSFailureRequest{Id: 1, Revision: 1})
	require.True(t, biz.IsLicenseReadOnly(e))
	require.Equal(t, 2, checker.calls)
	s.SetLicenseGuard(nil)
	_, e = s.Apply(t.Context(), &pb.ApplyDNSReconcileRequest{Confirmed: true})
	require.Error(t, e, "authenticated administrator required even outside HTTP")
}
