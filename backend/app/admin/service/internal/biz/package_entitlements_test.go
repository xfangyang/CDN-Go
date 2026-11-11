package biz

import (
	"math"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
)

func TestM503PackCatalogFields(t *testing.T) {
	// §8.5 and §6.2: explicit applicability and exact decimal storage.
	plans := []uint64{9007199254740993, 42}
	fields, err := ValidatePackCatalog("  FAKE fixture pack ", "99999999999999.000001", plans)
	require.NoError(t, err)
	require.Equal(t, "FAKE fixture pack", fields.Name)
	require.Equal(t, "99999999999999.000001", fields.Price.String())
	require.Equal(t, []uint64{42, 9007199254740993}, fields.PlanIDs)
	require.Equal(t, []uint64{9007199254740993, 42}, plans)
	require.True(t, PackAppliesToPlan(42, nil))
	require.True(t, PackAppliesToPlan(42, fields.PlanIDs))
	require.False(t, PackAppliesToPlan(41, fields.PlanIDs))
	require.False(t, PackAppliesToPlan(0, nil))

	for _, value := range []string{"", "-0.01", "1e4", "0.0000001", "100000000000000", "NaN"} {
		_, err := ValidatePackCatalog("FAKE fixture", value, nil)
		require.True(t, pb.IsPackageEntitlementsErrorReasonInvalidPrice(err), "%q: %v", value, err)
	}
	for _, list := range [][]uint64{{0}, {math.MaxUint64}, {2, 2}} {
		_, err := ValidatePackCatalog("FAKE fixture", "0", list)
		require.True(t, pb.IsPackageEntitlementsErrorReasonInvalidPlan(err), "%v: %v", list, err)
	}
	_, err = ValidatePackCatalog(" ", "0", nil)
	require.True(t, pb.IsPackageEntitlementsErrorReasonInvalidRequest(err))
}

func TestM503UpgradeQuotaStacking(t *testing.T) {
	// R-PKG-07/14: monthly traffic and count increments stack, and either CC source grants access.
	upgrades := []PackageUpgrade{
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC, 25},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC, 35},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_DOMAIN, 2},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_DOMAIN, 3},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_ROOT_DOMAIN, 4},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_NONSTD_PORT, 5},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_STREAM_PORT, 6},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_CUSTOM_CC, 1},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_CUSTOM_CC, 1},
	}
	added, err := SumPackageUpgrades(upgrades)
	require.NoError(t, err)
	require.Equal(t, PackageUpgradeQuota{60, 5, 4, 5, 6, true}, added)
	snapshot := &pb.UserPackageSnapshot{TrafficQuotaBytes: 100, DomainLimit: 2, RootDomainLimit: 1,
		StreamPortLimit: 8, ConnectionLimit: 9, Waf: true}
	effective, err := added.ApplyTo(snapshot)
	require.NoError(t, err)
	require.EqualValues(t, 160, effective.TrafficQuotaBytes)
	require.EqualValues(t, 7, effective.DomainLimit)
	require.EqualValues(t, 5, effective.RootDomainLimit)
	require.Zero(t, effective.NonstdPortLimit, "0 means unlimited")
	require.EqualValues(t, 14, effective.StreamPortLimit)
	require.EqualValues(t, 9, effective.ConnectionLimit)
	require.True(t, effective.Waf)
	require.True(t, effective.CustomCcAllowed)
	require.EqualValues(t, 100, snapshot.TrafficQuotaBytes)
	require.False(t, snapshot.CustomCcAllowed)
	unlimited, err := added.ApplyTo(&pb.UserPackageSnapshot{})
	require.NoError(t, err)
	require.Zero(t, unlimited.TrafficQuotaBytes)
	require.Zero(t, unlimited.DomainLimit)
	baseCC, err := (PackageUpgradeQuota{}).ApplyTo(&pb.UserPackageSnapshot{CustomCcAllowed: true})
	require.NoError(t, err)
	require.True(t, baseCC.CustomCcAllowed)
}

func TestM503UpgradeQuotaRejectsOverflow(t *testing.T) {
	// R-PKG-14: wrapping a cumulative count to zero would accidentally make it unlimited.
	for _, list := range [][]PackageUpgrade{
		{{pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC, math.MaxInt64}, {pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC, 1}},
		{{pb.UpgradePackType_UPGRADE_PACK_TYPE_DOMAIN, math.MaxUint32}, {pb.UpgradePackType_UPGRADE_PACK_TYPE_DOMAIN, 1}},
	} {
		_, err := SumPackageUpgrades(list)
		require.True(t, pb.IsPackageEntitlementsErrorReasonQuotaOverflow(err), "%v", err)
	}
	_, err := (PackageUpgradeQuota{TrafficBytes: 1}).ApplyTo(&pb.UserPackageSnapshot{TrafficQuotaBytes: math.MaxInt64})
	require.True(t, pb.IsPackageEntitlementsErrorReasonQuotaOverflow(err))
	_, err = (PackageUpgradeQuota{Domains: 1}).ApplyTo(&pb.UserPackageSnapshot{DomainLimit: math.MaxUint32})
	require.True(t, pb.IsPackageEntitlementsErrorReasonQuotaOverflow(err))

	for _, bad := range []PackageUpgrade{
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_UNSPECIFIED, 1},
		{pb.UpgradePackType(1000), 1},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_CUSTOM_CC, 0},
		{pb.UpgradePackType_UPGRADE_PACK_TYPE_STREAM_PORT, math.MaxUint32 + 1},
	} {
		_, err := SumPackageUpgrades([]PackageUpgrade{bad})
		require.True(t, pb.IsPackageEntitlementsErrorReasonInvalidRequest(err), "%v", err)
	}
}

func TestM503TrafficAllocationPriority(t *testing.T) {
	// R-PKG-09: spend monthly quota, then unexpired purchased packs ordered by expiry and ID.
	now := time.Date(2026, time.November, 30, 18, 0, 0, 0, time.UTC)
	balances := []TrafficPackBalance{
		{6, now.Add(-time.Hour), now.Add(48 * time.Hour), 30},
		{4, now.Add(-time.Hour), now.Add(24 * time.Hour), 10},
		{2, now, now.Add(24 * time.Hour), 40},
		{1, now.Add(-time.Hour), now, 500},
		{3, now.Add(time.Minute), now.Add(2 * time.Hour), 500},
	}
	result, err := AllocatePackageTraffic(100, 90, 65, now, balances)
	require.NoError(t, err)
	require.Equal(t, PackageTrafficAllocation{MonthlyBytes: 10, PackDebits: []TrafficPackDebit{{2, 40}, {4, 10}, {6, 5}}}, result)
	require.EqualValues(t, 6, balances[0].ID, "allocation leaves its input in place")

	// Resetting the monthly debit never returns the 55 bytes already spent from packs.
	afterReset, err := AllocatePackageTraffic(100, 0, 101, now.Add(8*time.Hour), []TrafficPackBalance{
		{6, now.Add(-time.Hour), now.Add(48 * time.Hour), 25},
	})
	require.NoError(t, err)
	require.Equal(t, PackageTrafficAllocation{MonthlyBytes: 100, PackDebits: []TrafficPackDebit{{6, 1}}}, afterReset)
}

func TestM503TrafficAllocationExhaustion(t *testing.T) {
	// R-PKG-09: an exact final debit exhausts the combined pools, and an expired balance is unusable.
	now := time.Date(2026, time.November, 30, 18, 0, 0, 0, time.UTC)
	pack := TrafficPackBalance{3, now.Add(-time.Hour), now.Add(time.Hour), 2}
	cases := []struct {
		name                   string
		quota, used, increment int64
		balances               []TrafficPackBalance
		want                   PackageTrafficAllocation
	}{
		{"base only", 10, 5, 2, []TrafficPackBalance{pack}, PackageTrafficAllocation{MonthlyBytes: 2}},
		{"exact total", 10, 9, 3, []TrafficPackBalance{pack}, PackageTrafficAllocation{MonthlyBytes: 1, PackDebits: []TrafficPackDebit{{3, 2}}, Exhausted: true}},
		{"uncovered", 10, 10, 4, []TrafficPackBalance{pack}, PackageTrafficAllocation{PackDebits: []TrafficPackDebit{{3, 2}}, UncoveredBytes: 2, Exhausted: true}},
		{"no consumption", 10, 10, 0, []TrafficPackBalance{pack}, PackageTrafficAllocation{}},
		{"unlimited", 0, math.MaxInt64, 9, []TrafficPackBalance{pack}, PackageTrafficAllocation{MonthlyBytes: 9}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AllocatePackageTraffic(tc.quota, tc.used, tc.increment, now, tc.balances)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
	_, err := AllocatePackageTraffic(10, 10, -1, now, nil)
	require.True(t, pb.IsPackageEntitlementsErrorReasonInvalidRequest(err))
}

func TestM503TrafficPackFixedDays(t *testing.T) {
	// R-PKG-09/U-069: the term is 24 hours, even when a local calendar day is longer.
	location, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	purchase := time.Date(2026, time.November, 1, 0, 30, 0, 0, location)
	expiry, err := TrafficPackExpiration(purchase, 1)
	require.NoError(t, err)
	require.Equal(t, 24*time.Hour, expiry.Sub(purchase))
	require.Equal(t, 23, expiry.In(location).Hour())
	_, err = TrafficPackExpiration(purchase, 0)
	require.True(t, pb.IsPackageEntitlementsErrorReasonInvalidRequest(err))
	_, err = TrafficPackExpiration(purchase, math.MaxUint32)
	require.True(t, pb.IsPackageEntitlementsErrorReasonInvalidRequest(err))
}
