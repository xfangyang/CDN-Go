package biz

import (
	"math"
	"time"
)

// PackageUsageTotals carries the three separate month counters of U-077/U-080.
type PackageUsageTotals struct {
	RawBytes  int64
	UsedBytes int64
	PoolBytes int64
}

// The derived counters have a signed 64-bit wire and storage domain. Values
// above that range already exhaust every finite monthly quota. Keep raw source
// rows separately, including when a counter reaches the representable ceiling.
func addUsageBytes(current, delta int64) int64 {
	if delta > math.MaxInt64-current {
		return math.MaxInt64
	}
	return current + max(delta, -current)
}

// Adjust keeps the original audit delta, with a separate zero floor for the
// two affected counters. It neither allocates nor refunds a traffic pack.
func (s PackageUsageTotals) Adjust(delta int64) PackageUsageTotals {
	s.UsedBytes = addUsageBytes(s.UsedBytes, delta)
	s.PoolBytes = addUsageBytes(s.PoolBytes, delta)
	return s
}

func (s PackageUsageTotals) RecordRaw(body int64) PackageUsageTotals {
	s.RawBytes = addUsageBytes(s.RawBytes, body)
	return s
}

func (s PackageUsageTotals) Allocate(quota, body int64, at time.Time, balances []TrafficPackBalance) (PackageUsageTotals, PackageTrafficAllocation, error) {
	allocation, err := AllocatePackageTraffic(quota, s.PoolBytes, body, at, balances)
	if err != nil {
		return s, PackageTrafficAllocation{}, err
	}
	s = s.RecordRaw(body)
	s.UsedBytes = addUsageBytes(s.UsedBytes, body)
	s.PoolBytes = addUsageBytes(s.PoolBytes, allocation.MonthlyBytes)
	return s, allocation, nil
}

// PackageUsageThreshold implements R-PKG-10. The next active pack expiry
// matters only while the monthly pool is already full.
func PackageUsageThreshold(quota, occupied int64, at time.Time, packs []TrafficPackBalance) (exhausted bool, nextExpiry time.Time) {
	if quota == 0 || occupied < quota {
		return false, time.Time{}
	}
	for _, pack := range packs {
		if pack.RemainingBytes > 0 && !at.Before(pack.PurchasedAt) && at.Before(pack.ExpiresAt) &&
			(nextExpiry.IsZero() || pack.ExpiresAt.Before(nextExpiry)) {
			nextExpiry = pack.ExpiresAt
		}
	}
	return nextExpiry.IsZero(), nextExpiry
}

// PackageNodeConnectionShare divides the package's cap among the distinct
// nodes selected by the line's effective routing rules (R-PKG-11).
func PackageNodeConnectionShare(limit uint32, members []LineMember) (share uint32, available bool, err error) {
	selected, err := SelectedLineIPs(members)
	if err != nil {
		return 0, false, err
	}
	nodes := map[uint64]struct{}{}
	for _, line := range selected {
		for _, member := range line {
			nodes[member.NodeID] = struct{}{}
		}
	}
	if len(nodes) == 0 {
		return 0, false, nil
	}
	count := uint64(len(nodes))
	return uint32((uint64(limit) + count - 1) / count), true, nil
}
