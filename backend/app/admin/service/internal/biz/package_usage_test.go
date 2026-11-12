package biz

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestM507DeploymentMonthBoundaries(t *testing.T) {
	for _, tc := range []struct {
		location string
		boundary time.Time
	}{
		{"America/Asuncion", time.Date(2017, 10, 1, 4, 0, 0, 0, time.UTC)},
		{"America/Havana", time.Date(2020, 11, 1, 4, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.location, func(t *testing.T) {
			loc, err := time.LoadLocation(tc.location)
			require.NoError(t, err)
			previous := tc.boundary.Add(-time.Microsecond)
			require.Equal(t, tc.boundary, PackageNextMonthStart(previous, loc))
			require.True(t, PackageMonthStart(previous, loc).Before(tc.boundary))
			require.Equal(t, tc.boundary, PackageMonthStart(tc.boundary, loc))
			require.Equal(t, tc.boundary, PackageMonthStart(tc.boundary.Add(time.Hour), loc))
		})
	}
}

func TestM507AdjustmentAndAllocation(t *testing.T) {
	at := time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC)
	packs := []TrafficPackBalance{{ID: 2, PurchasedAt: at.Add(-time.Hour), ExpiresAt: at.Add(time.Hour), RemainingBytes: 60}}
	total, allocation, err := (PackageUsageTotals{}).Allocate(100, 140, at, packs)
	require.NoError(t, err)
	require.Equal(t, []TrafficPackDebit{{PackID: 2, Bytes: 40}}, allocation.PackDebits)
	require.Equal(t, PackageUsageTotals{RawBytes: 140, UsedBytes: 140, PoolBytes: 100}, total)

	// U-078/U-080: preserve the old pack debit, release 60 from the monthly pool.
	packs[0].RemainingBytes = 20
	total = total.Adjust(-60)
	require.Equal(t, PackageUsageTotals{RawBytes: 140, UsedBytes: 80, PoolBytes: 40}, total)
	total, allocation, err = total.Allocate(100, 65, at.Add(time.Minute), packs)
	require.NoError(t, err)
	require.EqualValues(t, 60, allocation.MonthlyBytes)
	require.Equal(t, []TrafficPackDebit{{PackID: 2, Bytes: 5}}, allocation.PackDebits)
	require.Equal(t, PackageUsageTotals{RawBytes: 205, UsedBytes: 145, PoolBytes: 100}, total)

	// The fixed correction is replayed at the original timestamp. Its
	// excess may release no further bytes and cannot prepay a future minute.
	corrected := (PackageUsageTotals{RawBytes: 20, UsedBytes: 20, PoolBytes: 20}).Adjust(-100)
	require.Equal(t, PackageUsageTotals{RawBytes: 20}, corrected)
	corrected, allocation, err = corrected.Allocate(100, 90, at, nil)
	require.NoError(t, err)
	require.EqualValues(t, 90, allocation.MonthlyBytes)
	require.Equal(t, PackageUsageTotals{RawBytes: 110, UsedBytes: 90, PoolBytes: 90}, corrected)
	require.EqualValues(t, math.MaxInt64, corrected.Adjust(math.MaxInt64).UsedBytes)
}

func TestM507ThresholdAndDistinctNodeShare(t *testing.T) {
	at := time.Date(2026, 11, 12, 4, 0, 0, 0, time.UTC)
	packs := []TrafficPackBalance{{ID: 2, PurchasedAt: at.Add(-time.Hour), ExpiresAt: at.Add(time.Minute), RemainingBytes: 1}}
	exhausted, next := PackageUsageThreshold(100, 100, at, packs)
	require.False(t, exhausted)
	require.Equal(t, at.Add(time.Minute), next)
	exhausted, next = PackageUsageThreshold(100, 100, next, packs)
	require.True(t, exhausted)
	require.True(t, next.IsZero())
	exhausted, _ = PackageUsageThreshold(0, 100, at, nil)
	require.False(t, exhausted)

	// R-PKG-11: two records for a node contribute one share. An inactive
	// backup becomes active only after its primary is withdrawn.
	members := []LineMember{
		{NodeID: 11, IP: "192.0.2.11", DNSLine: "DEFAULT", Role: "PRIMARY", Weight: 1, Enabled: true, Available: true},
		{NodeID: 11, NodeIPID: 15, IP: "192.0.2.15", DNSLine: "DEFAULT", Role: "PRIMARY", Weight: 1, Enabled: true, Available: true},
		{NodeID: 12, IP: "192.0.2.12", DNSLine: "DEFAULT", Role: "PRIMARY", Weight: 1, Enabled: true, Available: true},
		{NodeID: 13, IP: "192.0.2.13", DNSLine: "DEFAULT", Role: "BACKUP", Weight: 1, Enabled: true, Available: true},
	}
	share, available, err := PackageNodeConnectionShare(9, members)
	require.NoError(t, err)
	require.True(t, available)
	require.EqualValues(t, 5, share)
	members[0].Available, members[1].Available = false, false
	share, available, err = PackageNodeConnectionShare(9, members)
	require.NoError(t, err)
	require.True(t, available)
	require.EqualValues(t, 9, share)
	members[2].Available = false
	share, available, err = PackageNodeConnectionShare(math.MaxUint32, members)
	require.NoError(t, err)
	require.True(t, available)
	require.EqualValues(t, math.MaxUint32, share)
}
