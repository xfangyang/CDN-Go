package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/idempotency"
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func testBindingChangeState(now time.Time) *BindingChangeState {
	return &BindingChangeState{License: &pb.License{Id: 12, Revision: 3, Status: pb.LicenseStatus_LICENSE_STATUS_ACTIVE, ValidFrom: timestamppb.New(now.Add(-time.Hour)), ExpiresAt: timestamppb.New(now.Add(time.Hour)), GraceDays: 7, BindingGeneration: 1}, Binding: &BindingState{ID: 13, LicenseID: 12, Generation: 1, IP: "192.0.2.1", MachineHash: "TEST ONLY hash", CredentialHash: "TEST ONLY credential hash", Ciphertext: "TEST ONLY encrypted credential"}}
}

// R-LIC-07/U-017: eligibility is explicit for every administrative/time/binding state.
// 正常期、宽限允许；暂停、吊销、到期边界、未激活和解绑拒绝。
func TestRLIC07U017StateMatrix(t *testing.T) {
	now := time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		modify  func(*BindingChangeState)
		allowed bool
	}{
		{"normal", func(*BindingChangeState) {}, true},
		{"grace", func(s *BindingChangeState) { s.License.ExpiresAt = timestamppb.New(now.Add(-time.Hour)) }, true},
		{"grace-last-nanosecond", func(s *BindingChangeState) {
			s.License.ExpiresAt = timestamppb.New(now.Add(-7*24*time.Hour + time.Nanosecond))
		}, true},
		{"grace-end", func(s *BindingChangeState) { s.License.ExpiresAt = timestamppb.New(now.Add(-7 * 24 * time.Hour)) }, false},
		{"suspended", func(s *BindingChangeState) { s.License.Status = pb.LicenseStatus_LICENSE_STATUS_SUSPENDED }, false},
		{"revoked", func(s *BindingChangeState) { s.License.Status = pb.LicenseStatus_LICENSE_STATUS_REVOKED }, false},
		{"unactivated", func(s *BindingChangeState) { s.License.ValidFrom = nil; s.License.ExpiresAt = nil }, false},
		{"unbound", func(s *BindingChangeState) { s.Binding = nil }, false},
		{"released", func(s *BindingChangeState) { s.Binding.Released = true }, false},
		{"mismatched-generation", func(s *BindingChangeState) { s.Binding.Generation++ }, false},
		{"generation-overflow", func(s *BindingChangeState) {
			s.License.BindingGeneration = math.MaxInt64
			s.Binding.Generation = math.MaxInt64
		}, false},
		{"missing-credential", func(s *BindingChangeState) { s.Binding.Ciphertext = "" }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := testBindingChangeState(now)
			c.modify(s)
			before := proto.Clone(s.License)
			err := ValidateBindingChange(s, now)
			if c.allowed {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.True(t, proto.Equal(before, s.License))
			r := bindingSummary(s, now)
			require.Equal(t, c.allowed, r.CanChangeIp)
			require.Equal(t, c.allowed, r.CanClearMachine)
			require.Equal(t, uint32(3), r.IpChangesRemaining)
		})
	}
	require.Error(t, ValidateBindingChange(nil, now))
}

// R-LIC-07/U-017: no-op requests consume nothing; the two quotas remain independent.
func TestRLIC07NoopAndIndependentQuotas(t *testing.T) {
	now := time.Now().UTC()
	s := testBindingChangeState(now)
	require.Equal(t, "BINDING_CHANGE_NOOP", reason(applyBindingChange(s, now, ChangeIPAction, s.Binding.IP)))
	require.Equal(t, uint64(1), s.Binding.Generation)
	require.NoError(t, applyBindingChange(s, now, ChangeIPAction, "192.0.2.2"))
	require.Equal(t, "BINDING_CHANGE_NOOP", reason(applyBindingChange(s, now, ChangeIPAction, "192.0.2.2")))
	require.NoError(t, applyBindingChange(s, now, ChangeIPAction, "192.0.2.1")) // reverting a pending target is a real change.
	require.Equal(t, uint32(2), s.IPChanges)
	require.NoError(t, applyBindingChange(s, now, ClearMachineAction, ""))
	require.Equal(t, "BINDING_CHANGE_NOOP", reason(applyBindingChange(s, now, ClearMachineAction, "")))
	require.Equal(t, uint32(1), s.MachineResets)
	require.NoError(t, applyBindingChange(s, now, ChangeIPAction, "192.0.2.3"))
	require.Equal(t, "BINDING_CHANGE_LIMIT", reason(applyBindingChange(s, now, ChangeIPAction, "192.0.2.4")))
	s.Binding.MachineHash = "TEST ONLY replacement hash"
	require.NoError(t, applyBindingChange(s, now, ClearMachineAction, ""))
	s.MachineResets = 3
	s.Binding.MachineHash = "TEST ONLY another hash"
	require.Equal(t, "BINDING_CHANGE_LIMIT", reason(applyBindingChange(s, now, ClearMachineAction, "")))
	require.Equal(t, "TEST ONLY encrypted credential", s.Binding.Ciphertext)
	require.Equal(t, "TEST ONLY credential hash", s.Binding.CredentialHash)
	require.Equal(t, "192.0.2.1", s.Binding.IP)
	for _, invalid := range []string{"", "127.0.0.1", "10.0.0.1", "169.254.1.1", "::1", "fe80::1", "fc00::1", "224.0.0.1", "0.0.0.0", "192.0.2.1/24", "example.invalid", "fe80::1%en0"} {
		_, err := NormalizeBindingIP(invalid)
		require.Error(t, err, invalid)
	}
	ip, err := NormalizeBindingIP("2001:DB8::1")
	require.NoError(t, err)
	require.Equal(t, "2001:db8::1", ip)
}

type bindingTestRepo struct {
	BindingChangeTx
	state                                      *BindingChangeState
	loadErr, usageErr, saveErr, transactionErr error
}

func (r *bindingTestRepo) Idempotency() idempotency.Repository { return nil }

func (r *bindingTestRepo) WithBindingChange(_ context.Context, f func(BindingChangeTx) error) error {
	if r.transactionErr != nil {
		return r.transactionErr
	}
	return f(r)
}
func (r *bindingTestRepo) Load(context.Context, StoreIdentity, uint64) (*BindingChangeState, error) {
	return r.state, r.loadErr
}
func (r *bindingTestRepo) Usage(context.Context, uint64, time.Time) (uint32, uint32, error) {
	return 0, 0, r.usageErr
}
func (r *bindingTestRepo) Save(context.Context, StoreIdentity, *BindingChangeState, string, time.Time) error {
	return r.saveErr
}

// M1-06: invalid requests and infrastructure failures are propagated, read-only states remain queryable.
func TestRLIC07SelfServiceValidationAndErrors(t *testing.T) {
	now := time.Now().UTC()
	repo := &bindingTestRepo{state: testBindingChangeState(now)}
	s, err := NewSelfService(repo, func() time.Time { return now })
	require.NoError(t, err)
	_, err = NewSelfService(nil, time.Now)
	require.Error(t, err)
	_, err = NewSelfService(repo, nil)
	require.Error(t, err)
	who := StoreIdentity{1, 2}
	ctx := t.Context()
	_, err = s.GetBinding(ctx, who, nil)
	require.Error(t, err)
	_, err = s.ChangeIP(ctx, who, "", nil)
	require.Error(t, err)
	_, err = s.ClearMachine(ctx, who, "", nil)
	require.Error(t, err)
	_, err = s.ClearMachine(ctx, StoreIdentity{}, "", &pb.GetSelfServiceRequest{Id: 12})
	require.Error(t, err)
	_, err = s.ChangeIP(ctx, who, "", &pb.ChangeLicenseIPRequest{Id: 12, TargetIp: "invalid"})
	require.Error(t, err)
	_, err = s.ChangeIP(ctx, who, "", &pb.ChangeLicenseIPRequest{Id: 12, TargetIp: "192.0.2.2"})
	require.NoError(t, err)
	_, err = s.ClearMachine(ctx, who, "", &pb.GetSelfServiceRequest{Id: 12})
	require.NoError(t, err)
	repo.state.License.Status = pb.LicenseStatus_LICENSE_STATUS_REVOKED
	r, err := s.GetBinding(ctx, who, &pb.GetSelfServiceRequest{Id: 12})
	require.NoError(t, err)
	require.Equal(t, "LICENSE_STATE_INVALID", r.UnavailableReason)
	failure := errors.New("TEST ONLY repository failure")
	repo.loadErr = failure
	_, err = s.GetBinding(ctx, who, &pb.GetSelfServiceRequest{Id: 12})
	require.ErrorIs(t, err, failure)
	repo.loadErr = nil
	repo.usageErr = failure
	_, err = s.ClearMachine(ctx, who, "", &pb.GetSelfServiceRequest{Id: 12})
	require.ErrorIs(t, err, failure)
	repo.usageErr = nil
	repo.state = testBindingChangeState(now)
	repo.saveErr = failure
	_, err = s.ChangeIP(ctx, who, "", &pb.ChangeLicenseIPRequest{Id: 12, TargetIp: "192.0.2.2"})
	require.ErrorIs(t, err, failure)
	repo.transactionErr = failure
	_, err = s.GetBinding(ctx, who, &pb.GetSelfServiceRequest{Id: 12})
	require.ErrorIs(t, err, failure)
}
