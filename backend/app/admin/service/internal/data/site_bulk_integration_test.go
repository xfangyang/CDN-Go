//go:build integration

package data

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// M6-05 批量修改 goes through the single-site update checks per site, and
// 解析检测 only reads DNS (R-SITE-04: the expected name is the package CNAME).
func TestM605PostgresSiteBatchUpdateAndDnsCheck(t *testing.T) {
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	a, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "a.bulk.test", "*.w.bulk.test"))
	require.NoError(t, err)
	b, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "b.bulk.test"))
	require.NoError(t, err)
	mask := &fieldmaskpb.FieldMask{Paths: []string{"cacheRules"}}
	data := &pb.Site{CacheRules: []*pb.SiteCacheRule{{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_ALL, TtlSeconds: 600}}}

	_, err = sites.BatchUpdate(f.ctx, m506Customer, &pb.BatchUpdateSitesRequest{Items: []*pb.SiteRef{{Id: a.Id, Revision: a.Revision}},
		Data: &pb.Site{Domains: []string{"x.test"}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"domains"}}})
	require.Equal(t, "SITE_UNSUPPORTED_FIELD", s2Reason(t, err))

	res, err := sites.BatchUpdate(f.ctx, m506Customer, &pb.BatchUpdateSitesRequest{Data: data, UpdateMask: mask,
		Items: []*pb.SiteRef{{Id: a.Id, Revision: a.Revision}, {Id: b.Id, Revision: b.Revision + 5}, {Id: a.Id, Revision: a.Revision}}})
	require.NoError(t, err)
	require.EqualValues(t, 1, res.Updated)
	require.EqualValues(t, 2, res.Failed)
	require.Empty(t, res.Results[0].Reason)
	require.NotEmpty(t, res.Results[1].Reason, "a stale revision fails only that site")
	require.Equal(t, "SITE_INVALID_REQUEST", res.Results[2].Reason, "a site listed twice")
	got, err := sites.Get(f.ctx, m506Customer, a.Id)
	require.NoError(t, err)
	require.EqualValues(t, 600, got.CacheRules[0].TtlSeconds)

	other, err := sites.BatchUpdate(f.ctx, m506Other, &pb.BatchUpdateSitesRequest{Data: data, UpdateMask: mask,
		Items: []*pb.SiteRef{{Id: b.Id, Revision: b.Revision}}})
	require.NoError(t, err)
	require.Equal(t, "SITE_NOT_FOUND", other.Results[0].Reason, "another customer's site")

	looked := []string{}
	sites.LookupCNAME = func(_ context.Context, host string) (string, error) {
		looked = append(looked, host)
		switch host {
		case "a.bulk.test":
			return pkg.CnameFqdn + ".", nil
		case "cdn-dns-check.w.bulk.test":
			return "elsewhere.example.", nil
		}
		return "", errors.New("TEST ONLY no such host")
	}
	check, err := sites.CheckDns(f.ctx, m506Customer, a.Id)
	require.NoError(t, err)
	require.Equal(t, pkg.CnameFqdn, check.Expected)
	require.Equal(t, []string{"a.bulk.test", "cdn-dns-check.w.bulk.test"}, looked)
	require.Equal(t, pb.SiteDnsStatus_SITE_DNS_STATUS_READY, check.Results[0].Status)
	require.Equal(t, "*.w.bulk.test", check.Results[1].Domain)
	require.Equal(t, pb.SiteDnsStatus_SITE_DNS_STATUS_NOT_READY, check.Results[1].Status)
	require.Equal(t, "elsewhere.example", check.Results[1].Cname)
	check, err = sites.CheckDns(f.ctx, m506Customer, b.Id)
	require.NoError(t, err)
	require.Equal(t, pb.SiteDnsStatus_SITE_DNS_STATUS_LOOKUP_FAILED, check.Results[0].Status)
	_, err = sites.CheckDns(f.ctx, m506Other, a.Id)
	require.Equal(t, "SITE_NOT_FOUND", s2Reason(t, err))
}
