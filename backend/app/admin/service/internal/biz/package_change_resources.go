package biz

import pb "cdn-go/api/gen/go/cdn/service/v1"

type PackageChangeResourceUsage struct {
	Websites    uint64
	Domains     uint64
	RootDomains uint64
	NonstdPorts uint64
	StreamPorts uint64
	Certs       uint64
	WebSocket   bool
	HTTP3       bool
	WAF         bool
	L2          bool
	CustomCC    bool
}

type PackageChangeViolation struct {
	Resource string
	Used     uint64
	Limit    uint32
}

// PackageChangeSnapshotViolations compares current use with target snapshot
// limits after applying the sold instance's existing upgrade grants.
// R-PKG-17 / U-085：分别校验网站数与域名数，自定义 CC 使用有效权益。
func PackageChangeSnapshotViolations(used PackageChangeResourceUsage, target *pb.UserPackageSnapshot, upgrades PackageUpgradeQuota) ([]PackageChangeViolation, error) {
	limits, err := upgrades.ApplyTo(target)
	if err != nil {
		return nil, err
	}
	var violations []PackageChangeViolation
	for _, count := range []PackageChangeViolation{
		{Resource: "WEBSITES", Used: used.Websites, Limit: limits.GetWebsiteLimit()},
		{Resource: "DOMAINS", Used: used.Domains, Limit: limits.DomainLimit},
		{Resource: "ROOT_DOMAINS", Used: used.RootDomains, Limit: limits.RootDomainLimit},
		{Resource: "NONSTD_PORTS", Used: used.NonstdPorts, Limit: limits.NonstdPortLimit},
		{Resource: "STREAM_PORTS", Used: used.StreamPorts, Limit: limits.StreamPortLimit},
		{Resource: "CERTIFICATES", Used: used.Certs, Limit: limits.CertLimit},
	} {
		if count.Limit != 0 && count.Used > uint64(count.Limit) {
			violations = append(violations, count)
		}
	}
	for _, feature := range []struct {
		name      string
		inUse     bool
		supported bool
	}{
		{"WEBSOCKET", used.WebSocket, limits.Websocket},
		{"HTTP3", used.HTTP3, limits.Http3},
		{"WAF", used.WAF, limits.Waf},
		{"L2", used.L2, limits.L2},
		{"CUSTOM_CC", used.CustomCC, limits.CustomCcAllowed},
	} {
		if feature.inUse && !feature.supported {
			violations = append(violations, PackageChangeViolation{Resource: feature.name})
		}
	}
	return violations, nil
}
