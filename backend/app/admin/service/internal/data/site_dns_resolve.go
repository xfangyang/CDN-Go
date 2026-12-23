package data

import (
	"context"
	"errors"
	"slices"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/userdnsapi"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
)

const siteDNSTTL = 600

// ResolveSite points a site's domains at its package CNAME with the owner's own
// DNS APIs. It only ever creates: a name that already has any record is left
// exactly as it is. / docs/decisions/2026-12-23-site-dns-auto.md, R-SITE-13
func (r *UserDNSAPIRepo) ResolveSite(ctx context.Context, owner uint64, siteID uint64) (*pb.ResolveSiteDNSResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.dns.Nodes.client
	// An owner of zero would read any site.
	if owner == 0 || owner > uint64(^uint32(0)) {
		return nil, biz.SiteError("NOT_FOUND")
	}
	row, err := siteRow(ctx, c, siteID, uint32(owner), false)
	if err != nil {
		return nil, err
	}
	pkg, err := c.UserPackage.Get(ctx, row.UserPackageID)
	if err != nil {
		return nil, err
	}
	target := strings.TrimSuffix(strings.ToLower(pkg.CnameFqdn), ".")
	if target == "" {
		return nil, biz.DNSError("NO_CNAME")
	}
	domains, err := siteDomains(ctx, c, row.ID)
	if err != nil {
		return nil, err
	}
	apis, err := c.UserDNSAPI.Query().Where(userdnsapi.UserIDEQ(owner)).Order(userdnsapi.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(apis) == 0 {
		return nil, biz.DNSError("NO_DNS_API")
	}
	providers, broken := []dnsprovider.Provider{}, false
	for _, api := range apis {
		cred, err := openUserDNSAPI(r.dns, api)
		if err != nil {
			return nil, err
		}
		p, err := r.dns.BuildProvider(cred.Config(api.Provider))
		if err != nil {
			broken = true
			continue
		}
		providers = append(providers, p)
	}
	result := &pb.ResolveSiteDNSResponse{Target: target}
	for _, domain := range domains {
		result.Records = append(result.Records, &pb.SiteDNSRecord{
			Domain: domain, Result: resolveDomain(ctx, providers, broken, domain, target, pkg.LineFqdn),
		})
	}
	return result, nil
}

// resolveDomain adds target for one name. A record that already points at the
// package's line CNAME counts as correct too, as it does in 解析检测.
func resolveDomain(ctx context.Context, providers []dnsprovider.Provider, broken bool, domain, target, line string) pb.SiteDNSResolveResult {
	const failed = pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_FAILED
	name := strings.TrimSuffix(strings.ToLower(domain), ".")
	var provider dnsprovider.Provider
	var zone dnsprovider.Zone
	for _, p := range providers {
		z, err := findManagingZone(ctx, p, name)
		if err == nil {
			// The most specific zone wins across accounts.
			if len(z.Name) > len(zone.Name) {
				provider, zone = p, z
			}
			continue
		}
		var pe *dnsprovider.Error
		if !errors.As(err, &pe) || pe.Kind != dnsprovider.NotFound {
			broken = true
		}
	}
	if provider == nil {
		if broken {
			return failed
		}
		return pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_NO_ZONE
	}
	// A CNAME cannot share the zone root with its NS, SOA and mail records.
	if name == zone.Name {
		return pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_APEX
	}
	rows, err := provider.ListRecords(ctx, zone, dnsprovider.RecordFilter{Name: name})
	if err != nil {
		return failed
	}
	if len(rows) > 0 {
		if !slices.ContainsFunc(rows, func(r dnsprovider.Record) bool {
			return r.Type != "CNAME" || len(r.Values) != 1 || !biz.CNAMEReady(r.Values[0], target, line)
		}) {
			return pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_ALREADY
		}
		return pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_EXISTS
	}
	// No record ID: the provider adds a record and cannot touch another one.
	_, err = provider.UpsertRecord(ctx, zone, dnsprovider.Record{
		Name: name, Type: "CNAME", Values: []string{target}, TTL: siteDNSTTL, Line: "DEFAULT",
	})
	var pe *dnsprovider.Error
	switch {
	case err == nil:
		return pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_CREATED
	case errors.As(err, &pe) && pe.Kind == dnsprovider.Conflict:
		return pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_EXISTS
	default:
		return failed
	}
}
