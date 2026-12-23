//go:build integration

package data

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/dnsprovider"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

// R-SITE-13: adding a site's records with the customer's own DNS API only ever
// creates; existing records, the zone root and other users stay untouched.
func TestRSITE13PostgresResolveSiteDNS(t *testing.T) {
	f := newM506(t)
	store := &m402Provider{rows: map[string]dnsprovider.Record{
		"old": {ID: "old", Name: "shop.example.test", Type: "A", Values: []string{"192.0.2.9"}, TTL: 600, Line: "DEFAULT"},
	}}
	f.dns.repo.BuildProvider = func(c dnsprovider.Config) (dnsprovider.Provider, error) {
		return &zonedProvider{m402AccountProvider: &m402AccountProvider{store: store, config: c}, zone: "example.test"}, nil
	}
	repo := NewUserDNSAPIRepo(f.dns.repo)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	site, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "www.example.test", "shop.example.test", "example.test", "www.elsewhere.test"))
	require.NoError(t, err)

	// Selling the package wrote its own records; count from here.
	before := store.creates + store.updates + store.deletes
	writes := func() int { return store.creates + store.updates + store.deletes - before }
	_, err = repo.ResolveSite(f.ctx, uint64(m506Customer), site.Id)
	require.Equal(t, "DNS_NO_DNS_API", s2Reason(t, err))
	_, err = repo.Create(f.ctx, uint64(m506Customer), &pb.UserDNSAPI{Name: trans.Ptr("dns"), Provider: trans.Ptr("cloudflare"), CredentialsJson: trans.Ptr(m402Credentials("FAKE_RSITE13_TOKEN_0001"))})
	require.NoError(t, err)
	_, err = repo.ResolveSite(f.ctx, uint64(m506Other), site.Id)
	require.Equal(t, "SITE_NOT_FOUND", s2Reason(t, err))
	require.Zero(t, writes())

	target := f.c.UserPackage.GetX(f.ctx, pkg.ID).CnameFqdn
	results := func() map[string]pb.SiteDNSResolveResult {
		got, err := repo.ResolveSite(f.ctx, uint64(m506Customer), site.Id)
		require.NoError(t, err)
		require.Equal(t, target, got.Target)
		out := map[string]pb.SiteDNSResolveResult{}
		for _, record := range got.Records {
			out[record.Domain] = record.Result
		}
		return out
	}
	require.Equal(t, map[string]pb.SiteDNSResolveResult{
		"www.example.test":   pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_CREATED,
		"shop.example.test":  pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_EXISTS,
		"example.test":       pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_APEX,
		"www.elsewhere.test": pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_NO_ZONE,
	}, results())
	require.Equal(t, 1, writes())
	require.Equal(t, []string{"192.0.2.9"}, store.rows["old"].Values)
	require.Equal(t, pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_ALREADY, results()["www.example.test"])
	require.Equal(t, 1, writes())
	// A record on the line CNAME is correct as well.
	line := f.c.UserPackage.GetX(f.ctx, pkg.ID).LineFqdn
	require.NotEmpty(t, line)
	old := store.rows["old"]
	old.Type, old.Values = "CNAME", []string{line}
	store.rows["old"] = old
	require.Equal(t, pb.SiteDNSResolveResult_SITE_DNS_RESOLVE_RESULT_ALREADY, results()["shop.example.test"])
	require.Equal(t, 1, writes())
}
