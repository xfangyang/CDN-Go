package biz

import (
	"cmp"
	"math"
	"slices"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/money"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type PackCatalogFields struct {
	Name    string
	Price   money.Amount
	PlanIDs []uint64
}

// ValidatePackCatalog normalizes the shared catalog fields in §8.5.
func ValidatePackCatalog(name, price string, plans []uint64) (PackCatalogFields, error) {
	name, err := PackageName(name)
	if err != nil {
		return PackCatalogFields{}, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("请填写有效的商品名称").WithCause(err)
	}
	amount, err := money.Parse(price)
	if err != nil {
		return PackCatalogFields{}, pb.ErrorPackageEntitlementsErrorReasonInvalidPrice("价格须为可精确存储的非负十进制金额").WithCause(err)
	}
	if amount.Decimal().IsNegative() {
		return PackCatalogFields{}, pb.ErrorPackageEntitlementsErrorReasonInvalidPrice("价格须为非负金额")
	}
	ids := append([]uint64{}, plans...)
	slices.Sort(ids)
	for i, id := range ids {
		if !ValidNodeID(id) || (i > 0 && ids[i-1] == id) {
			return PackCatalogFields{}, pb.ErrorPackageEntitlementsErrorReasonInvalidPlan("适用方案必须为有效且不重复的套餐方案")
		}
	}
	return PackCatalogFields{Name: name, Price: amount, PlanIDs: ids}, nil
}

// PackAppliesToPlan implements the empty-list convention in §8.5.
func PackAppliesToPlan(plan uint64, applicable []uint64) bool {
	return ValidNodeID(plan) && (len(applicable) == 0 || slices.Contains(applicable, plan))
}

func ValidateUpgradeQuantity(kind pb.UpgradePackType, quantity int64) error {
	if quantity <= 0 || !knownUpgradeType(kind) {
		return pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("升级包类型或数量无效")
	}
	if kind != pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC && quantity > math.MaxUint32 {
		return pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("升级包数量超出范围")
	}
	return nil
}

func knownUpgradeType(kind pb.UpgradePackType) bool {
	switch kind {
	case pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC, pb.UpgradePackType_UPGRADE_PACK_TYPE_DOMAIN,
		pb.UpgradePackType_UPGRADE_PACK_TYPE_ROOT_DOMAIN, pb.UpgradePackType_UPGRADE_PACK_TYPE_NONSTD_PORT,
		pb.UpgradePackType_UPGRADE_PACK_TYPE_STREAM_PORT, pb.UpgradePackType_UPGRADE_PACK_TYPE_CUSTOM_CC:
		return true
	default:
		return false
	}
}

type PackageUpgrade struct {
	Type     pb.UpgradePackType
	Quantity int64
}

// PackageUpgradeQuota contains only the increments from effective R-PKG-14 grants.
type PackageUpgradeQuota struct {
	TrafficBytes    int64  `json:"traffic_quota_bytes,omitempty"`
	Domains         uint32 `json:"domain_limit,omitempty"`
	RootDomains     uint32 `json:"root_domain_limit,omitempty"`
	NonstdPorts     uint32 `json:"nonstd_port_limit,omitempty"`
	StreamPorts     uint32 `json:"stream_port_limit,omitempty"`
	CustomCCAllowed bool   `json:"custom_cc_allowed,omitempty"`
}

// SumPackageUpgrades combines already eligible grants (R-PKG-14).
func SumPackageUpgrades(grants []PackageUpgrade) (PackageUpgradeQuota, error) {
	var quota PackageUpgradeQuota
	for _, grant := range grants {
		if err := ValidateUpgradeQuantity(grant.Type, grant.Quantity); err != nil {
			return PackageUpgradeQuota{}, err
		}
		var count *uint32
		switch grant.Type {
		case pb.UpgradePackType_UPGRADE_PACK_TYPE_TRAFFIC:
			if grant.Quantity > math.MaxInt64-quota.TrafficBytes {
				return PackageUpgradeQuota{}, upgradeQuotaOverflow()
			}
			quota.TrafficBytes += grant.Quantity
		case pb.UpgradePackType_UPGRADE_PACK_TYPE_DOMAIN:
			count = &quota.Domains
		case pb.UpgradePackType_UPGRADE_PACK_TYPE_ROOT_DOMAIN:
			count = &quota.RootDomains
		case pb.UpgradePackType_UPGRADE_PACK_TYPE_NONSTD_PORT:
			count = &quota.NonstdPorts
		case pb.UpgradePackType_UPGRADE_PACK_TYPE_STREAM_PORT:
			count = &quota.StreamPorts
		case pb.UpgradePackType_UPGRADE_PACK_TYPE_CUSTOM_CC:
			quota.CustomCCAllowed = true
		}
		if count != nil {
			if grant.Quantity > int64(math.MaxUint32-*count) {
				return PackageUpgradeQuota{}, upgradeQuotaOverflow()
			}
			*count += uint32(grant.Quantity)
		}
	}
	return quota, nil
}

// ApplyTo combines increments with a sold snapshot. A zero limit retains the
// unlimited meaning in §8.5. The result never changes the purchase snapshot.
func (q PackageUpgradeQuota) ApplyTo(snapshot *pb.UserPackageSnapshot) (*pb.UserPackageSnapshot, error) {
	if snapshot == nil || snapshot.GetTrafficQuotaBytes() < 0 || q.TrafficBytes < 0 {
		return nil, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("套餐额度无效")
	}
	result := proto.CloneOf(snapshot)
	if result.TrafficQuotaBytes != 0 {
		if q.TrafficBytes > math.MaxInt64-result.TrafficQuotaBytes {
			return nil, upgradeQuotaOverflow()
		}
		result.TrafficQuotaBytes += q.TrafficBytes
	}
	for _, limit := range []struct {
		base  *uint32
		extra uint32
	}{
		{&result.DomainLimit, q.Domains},
		{&result.RootDomainLimit, q.RootDomains},
		{&result.NonstdPortLimit, q.NonstdPorts},
		{&result.StreamPortLimit, q.StreamPorts},
	} {
		if *limit.base != 0 {
			if limit.extra > math.MaxUint32-*limit.base {
				return nil, upgradeQuotaOverflow()
			}
			*limit.base += limit.extra
		}
	}
	result.CustomCcAllowed = result.CustomCcAllowed || q.CustomCCAllowed
	return result, nil
}

func upgradeQuotaOverflow() error {
	return pb.ErrorPackageEntitlementsErrorReasonQuotaOverflow("升级后的套餐额度超出存储范围")
}

// TrafficPackExpiration counts fixed 24-hour days from purchase (R-PKG-09, U-069).
func TrafficPackExpiration(purchasedAt time.Time, days uint32) (time.Time, error) {
	if days == 0 || purchasedAt.IsZero() {
		return time.Time{}, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("流量包有效天数或起始时间无效")
	}
	if err := timestamppb.New(purchasedAt).CheckValid(); err != nil {
		return time.Time{}, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("流量包购买时间超出范围").WithCause(err)
	}
	expires := time.Unix(purchasedAt.Unix()+int64(days)*86400, int64(purchasedAt.Nanosecond())).UTC()
	if err := timestamppb.New(expires).CheckValid(); err != nil {
		return time.Time{}, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("流量包到期时间超出范围").WithCause(err)
	}
	return expires, nil
}

type TrafficPackBalance struct {
	ID             uint64
	PurchasedAt    time.Time
	ExpiresAt      time.Time
	RemainingBytes int64
}

type TrafficPackDebit struct {
	PackID uint64
	Bytes  int64
}

type PackageTrafficAllocation struct {
	MonthlyBytes   int64
	PackDebits     []TrafficPackDebit
	UncoveredBytes int64
	Exhausted      bool
}

// AllocatePackageTraffic applies R-PKG-09 to one nonnegative usage increment.
// monthlyUsed is the amount already debited from the monthly pool. The caller
// supplies the correct month and retains the history of prior allocations.
func AllocatePackageTraffic(quota, monthlyUsed, usage int64, at time.Time, balances []TrafficPackBalance) (PackageTrafficAllocation, error) {
	if quota < 0 || monthlyUsed < 0 || usage < 0 || at.IsZero() {
		return PackageTrafficAllocation{}, pb.ErrorPackageEntitlementsErrorReasonInvalidRequest("流量额度、用量或计量时间无效")
	}
	if quota == 0 {
		return PackageTrafficAllocation{MonthlyBytes: usage}, nil
	}
	monthlyAvailable := max(quota-monthlyUsed, 0)
	monthly := min(monthlyAvailable, usage)
	result := PackageTrafficAllocation{MonthlyBytes: monthly, UncoveredBytes: usage - monthly, Exhausted: monthlyAvailable == monthly}
	if !result.Exhausted {
		return result, nil
	}

	eligible := make([]TrafficPackBalance, 0, len(balances))
	for _, pack := range balances {
		if pack.RemainingBytes > 0 && !at.Before(pack.PurchasedAt) && at.Before(pack.ExpiresAt) {
			eligible = append(eligible, pack)
		}
	}
	slices.SortFunc(eligible, func(a, b TrafficPackBalance) int {
		if order := a.ExpiresAt.Compare(b.ExpiresAt); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})

	for _, pack := range eligible {
		debit := min(result.UncoveredBytes, pack.RemainingBytes)
		if debit > 0 {
			result.PackDebits = append(result.PackDebits, TrafficPackDebit{PackID: pack.ID, Bytes: debit})
			result.UncoveredBytes -= debit
		}
		if debit < pack.RemainingBytes {
			result.Exhausted = false
			break
		}
	}
	return result, nil
}
