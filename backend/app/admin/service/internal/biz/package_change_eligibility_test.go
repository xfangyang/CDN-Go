package biz

import (
	"math"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

func TestM511PackageChangeSource_R_PKG_16(t *testing.T) {
	now := time.Date(2026, 11, 12, 3, 0, 0, 0, time.UTC)
	valid := PackageChangeSource{
		PlanID: 15, RootDomainID: 2, Status: pb.UserPackageStatus_USER_PACKAGE_STATUS_ACTIVE, ExpiresAt: now.Add(time.Hour),
	}
	require.NoError(t, ValidatePackageChangeSource(now, valid))
	exhausted := valid
	exhausted.Status = pb.UserPackageStatus_USER_PACKAGE_STATUS_DISABLED
	exhausted.DisableReasons = []string{"TRAFFIC_EXHAUSTED"}
	require.NoError(t, ValidatePackageChangeSource(now, exhausted))

	for _, reason := range []string{"ADMIN", "EXPIRED", "ARREARS"} {
		t.Run(reason, func(t *testing.T) {
			blocked := exhausted
			blocked.DisableReasons = []string{"TRAFFIC_EXHAUSTED", reason}
			require.Equal(t, "PACKAGE_CHANGE_SOURCE_UNAVAILABLE", kerrors.Reason(ValidatePackageChangeSource(now, blocked)))
		})
	}
	for _, status := range []pb.UserPackageStatus{
		pb.UserPackageStatus_USER_PACKAGE_STATUS_DISABLED,
		pb.UserPackageStatus_USER_PACKAGE_STATUS_EXPIRED,
		pb.UserPackageStatus_USER_PACKAGE_STATUS_DELETED,
	} {
		blocked := valid
		blocked.Status = status
		require.Equal(t, "PACKAGE_CHANGE_SOURCE_UNAVAILABLE", kerrors.Reason(ValidatePackageChangeSource(now, blocked)))
	}
	// Recheck the wall-clock boundary even if the expiration task has not run.
	ended := valid
	ended.ExpiresAt = now
	require.Equal(t, "PACKAGE_CHANGE_SOURCE_UNAVAILABLE", kerrors.Reason(ValidatePackageChangeSource(now, ended)))
	valid.ChangePending = true
	require.Equal(t, "PACKAGE_CHANGE_IN_PROGRESS", kerrors.Reason(ValidatePackageChangeSource(now, valid)))
}

func TestM511PackageChangeTarget_R_PKG_16(t *testing.T) {
	source := PackageChangeSource{PlanID: 15, RootDomainID: 2}
	target := PackageChangeTarget{
		PlanID: 17, RootDomainID: 2, Enabled: true, SaleScope: pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC,
	}
	require.NoError(t, ValidatePackageChangeTarget(source, target))
	for _, test := range []struct {
		name   string
		mutate func(*PackageChangeTarget)
	}{
		{"disabled", func(v *PackageChangeTarget) { v.Enabled = false }},
		{"same plan", func(v *PackageChangeTarget) { v.PlanID = source.PlanID }},
		{"different root", func(v *PackageChangeTarget) { v.RootDomainID = 3 }},
		{"assignment absent", func(v *PackageChangeTarget) { v.SaleScope = pb.PackageSaleScope_PACKAGE_SALE_SCOPE_ASSIGNED }},
	} {
		t.Run(test.name, func(t *testing.T) {
			blocked := target
			test.mutate(&blocked)
			require.Equal(t, "PACKAGE_CHANGE_TARGET_UNAVAILABLE", kerrors.Reason(ValidatePackageChangeTarget(source, blocked)))
		})
	}
	target.SaleScope, target.Assigned = pb.PackageSaleScope_PACKAGE_SALE_SCOPE_ASSIGNED, true
	require.NoError(t, ValidatePackageChangeTarget(source, target))
}

func TestM511PackageChangeSnapshotViolations_R_PKG_17(t *testing.T) {
	target := &pb.UserPackageSnapshot{
		DomainLimit: 3, RootDomainLimit: 1, NonstdPortLimit: 5, StreamPortLimit: 2, CertLimit: 3, Waf: true,
	}
	used := PackageChangeResourceUsage{
		Domains: 6, RootDomains: 3, NonstdPorts: 8, StreamPorts: 4, Certs: 4,
		WebSocket: true, HTTP3: true, WAF: true, L2: true,
	}
	upgrades := PackageUpgradeQuota{Domains: 2, RootDomains: 1, NonstdPorts: 3, StreamPorts: 1}
	violations, err := PackageChangeSnapshotViolations(used, target, upgrades)
	require.NoError(t, err)
	require.Equal(t, []PackageChangeViolation{
		{Resource: "DOMAINS", Used: 6, Limit: 5},
		{Resource: "ROOT_DOMAINS", Used: 3, Limit: 2},
		{Resource: "STREAM_PORTS", Used: 4, Limit: 3},
		{Resource: "CERTIFICATES", Used: 4, Limit: 3},
		{Resource: "WEBSOCKET"}, {Resource: "HTTP3"}, {Resource: "L2"},
	}, violations)
	require.EqualValues(t, 3, target.DomainLimit)
	require.EqualValues(t, 5, target.NonstdPortLimit)

	// Zero is unlimited in the catalog, even when a grant also supplies capacity.
	target = &pb.UserPackageSnapshot{}
	used = PackageChangeResourceUsage{
		Domains: math.MaxUint64, RootDomains: math.MaxUint64, NonstdPorts: math.MaxUint64, StreamPorts: math.MaxUint64, Certs: math.MaxUint64,
		WAF: true,
	}
	violations, err = PackageChangeSnapshotViolations(used, target, upgrades)
	require.NoError(t, err)
	require.Equal(t, []PackageChangeViolation{{Resource: "WAF"}}, violations)

	target = &pb.UserPackageSnapshot{DomainLimit: math.MaxUint32}
	violations, err = PackageChangeSnapshotViolations(used, target, upgrades)
	require.Error(t, err)
	require.Nil(t, violations)
}

func TestM511PackageChangeWebsiteAndCustomCC_U085(t *testing.T) {
	used := PackageChangeResourceUsage{Websites: 3, Domains: 12, CustomCC: true}
	target := &pb.UserPackageSnapshot{WebsiteLimit: 2}
	violations, err := PackageChangeSnapshotViolations(used, target, PackageUpgradeQuota{Domains: 50, CustomCCAllowed: true})
	require.NoError(t, err)
	require.Equal(t, []PackageChangeViolation{{Resource: "WEBSITES", Used: 3, Limit: 2}}, violations)
	require.False(t, target.CustomCcAllowed, "the effective CC grant does not rewrite the target plan")

	// An omitted website limit is unlimited, independently of the domain limit.
	target = &pb.UserPackageSnapshot{DomainLimit: 11}
	violations, err = PackageChangeSnapshotViolations(used, target, PackageUpgradeQuota{})
	require.NoError(t, err)
	require.Equal(t, []PackageChangeViolation{
		{Resource: "DOMAINS", Used: 12, Limit: 11}, {Resource: "CUSTOM_CC"},
	}, violations)

	target.WebsiteLimit, target.DomainLimit, target.CustomCcAllowed = 3, 12, true
	violations, err = PackageChangeSnapshotViolations(used, target, PackageUpgradeQuota{})
	require.NoError(t, err)
	require.Empty(t, violations)
}
