package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"testing"
	"time"
)

type adminFake struct {
	l        *pb.License
	audits   int
	released bool
	fail     string
}

func (f *adminFake) CreateLicense(context.Context, uint64, uint64, uint64) (*pb.License, error) {
	return proto.Clone(f.l).(*pb.License), nil
}
func (f *adminFake) WithLicense(ctx context.Context, _ uint64, fn func(LicenseAdminTx) error) error {
	copy := *f
	copy.l = proto.Clone(f.l).(*pb.License)
	if err := fn(&copy); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	*f = copy
	return nil
}
func (f *adminFake) License() *pb.License { return f.l }
func (f *adminFake) Save(context.Context) error {
	if f.fail == "save" {
		return errors.New("test-only-save-failure")
	}
	return nil
}
func (f *adminFake) Release(context.Context, time.Time) error { f.released = true; return nil }
func (f *adminFake) Audit(context.Context, uint64, string, string, *pb.License) error {
	if f.fail == "audit" {
		return errors.New("test-only-audit-failure")
	}
	f.audits++
	return nil
}

// M1-04/U-015：全部状态/动作矩阵，包括终态和非法转换回滚。
func TestM104TerminalStateMatrix(t *testing.T) {
	for _, status := range []pb.LicenseStatus{pb.LicenseStatus_LICENSE_STATUS_ACTIVE, pb.LicenseStatus_LICENSE_STATUS_SUSPENDED, pb.LicenseStatus_LICENSE_STATUS_REVOKED} {
		for _, action := range []string{"suspend", "resume", "revoke", "extend", "node-limit", "unbind"} {
			t.Run(status.String()+"/"+action, func(t *testing.T) {
				f := &adminFake{l: &pb.License{Id: 1, Revision: 1, Status: status, DurationDays: 30, NodeLimit: 5, Bound: true, BindingGeneration: 3}}
				c := NewLicenseAdmin(f, time.Now)
				req := &pb.LicenseActionRequest{Id: 1, Revision: 1, Reason: "test-only-reason"}
				if action == "extend" {
					req.Days = 5
				}
				if action == "node-limit" {
					req.NodeLimit = 1
				}
				allowed := action == "unbind" || (status != pb.LicenseStatus_LICENSE_STATUS_REVOKED && ((action == "suspend" && status == pb.LicenseStatus_LICENSE_STATUS_ACTIVE) || (action == "resume" && status == pb.LicenseStatus_LICENSE_STATUS_SUSPENDED) || action == "revoke" || action == "extend" || action == "node-limit"))
				before := proto.Clone(f.l)
				out, err := c.Action(t.Context(), 9, action, req)
				if !allowed {
					require.Error(t, err)
					require.Nil(t, out)
					require.True(t, proto.Equal(before, f.l))
					require.Zero(t, f.audits)
					require.False(t, f.released)
					return
				}
				require.NoError(t, err)
				require.Equal(t, uint64(2), out.Revision)
				require.Equal(t, 1, f.audits)
				if action == "unbind" {
					require.False(t, out.Bound)
					require.Equal(t, uint64(4), out.BindingGeneration)
					require.Equal(t, status, out.Status)
					require.True(t, f.released)
				}
				if action == "extend" || action == "node-limit" {
					require.Equal(t, status, out.Status)
				}
			})
		}
	}
}

// M1-04/R-LIC-09：延期公式、未激活累计、审计失败回滚、版本并发保护。
func TestM104ExtendAndAtomicAudit(t *testing.T) {
	now := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	for _, end := range []*timestamppb.Timestamp{nil, timestamppb.New(now.AddDate(0, 0, -1)), timestamppb.New(now.AddDate(0, 0, 10))} {
		f := &adminFake{l: &pb.License{Id: 1, Revision: 1, Status: pb.LicenseStatus_LICENSE_STATUS_SUSPENDED, DurationDays: 30, ExpiresAt: end}}
		c := NewLicenseAdmin(f, func() time.Time { return now })
		r := &pb.LicenseActionRequest{Id: 1, Revision: 1, Reason: "test-only", Days: 5}
		out, err := c.Action(t.Context(), 1, "extend", r)
		require.NoError(t, err)
		require.Equal(t, pb.LicenseStatus_LICENSE_STATUS_SUSPENDED, out.Status)
		if end == nil {
			require.Equal(t, int32(35), out.DurationDays)
		} else {
			base := now
			if end.AsTime().After(base) {
				base = end.AsTime()
			}
			require.Equal(t, base.AddDate(0, 0, 5), out.ExpiresAt.AsTime())
		}
		_, err = c.Action(t.Context(), 1, "extend", r)
		require.Error(t, err)
	}
	for _, failure := range []string{"save", "audit"} {
		f := &adminFake{l: &pb.License{Id: 1, Revision: 1, Status: pb.LicenseStatus_LICENSE_STATUS_ACTIVE, Bound: true, BindingGeneration: 1}, fail: failure}
		c := NewLicenseAdmin(f, time.Now)
		before := proto.Clone(f.l)
		_, err := c.Action(t.Context(), 1, "unbind", &pb.LicenseActionRequest{Id: 1, Revision: 1, Reason: "test-only"})
		require.Error(t, err)
		require.True(t, proto.Equal(before, f.l))
		require.False(t, f.released)
		require.Zero(t, f.audits)
	}
}
