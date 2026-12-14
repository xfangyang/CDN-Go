//go:build integration

package data

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
)

// R-SITE-02: new sites copy the most specific 默认设置 template (USER, then
// the package's AREA, then GLOBAL); editing a template never changes existing sites.
func TestRSITE02PostgresSiteDefaults(t *testing.T) {
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	area, err := packageArea(f.ctx, f.c, pkg)
	require.NoError(t, err)
	global := pb.SiteDefaultScope_SITE_DEFAULT_SCOPE_GLOBAL
	areaScope := pb.SiteDefaultScope_SITE_DEFAULT_SCOPE_AREA
	rule := func(ttl uint32) []*pb.SiteCacheRule {
		return []*pb.SiteCacheRule{{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_SUFFIX, Value: ".png", TtlSeconds: ttl}}
	}

	// Nothing stored: the built-in values, stored=false.
	got, err := sites.GetDefaults(f.ctx, 0, &pb.GetSiteDefaultsRequest{Scope: global})
	require.NoError(t, err)
	require.False(t, got.Stored)
	require.Equal(t, []uint32{80}, got.Template.HttpPorts)

	// Customers reach only their own USER template.
	_, err = sites.GetDefaults(f.ctx, m506Customer, &pb.GetSiteDefaultsRequest{Scope: global})
	require.Equal(t, "SITE_INVALID_REQUEST", s2Reason(t, err))
	_, err = sites.UpdateDefaults(f.ctx, 0, &pb.UpdateSiteDefaultsRequest{Defaults: &pb.SiteDefaults{Scope: areaScope, ScopeId: 999999}})
	require.Equal(t, "SITE_INVALID_REQUEST", s2Reason(t, err), "the area must exist")

	// GLOBAL, then AREA: the area template wins for a package in that area.
	_, err = sites.UpdateDefaults(f.ctx, 0, &pb.UpdateSiteDefaultsRequest{Defaults: &pb.SiteDefaults{Scope: global,
		Template: &pb.Site{CacheRules: rule(60), Origin: &pb.SiteOrigin{Servers: []*pb.SiteOriginServer{{Address: "192.0.2.99"}}}}}})
	require.NoError(t, err)
	stored, err := sites.UpdateDefaults(f.ctx, 0, &pb.UpdateSiteDefaultsRequest{Defaults: &pb.SiteDefaults{Scope: areaScope, ScopeId: area,
		Template: &pb.Site{CacheRules: rule(120), Https: &pb.SiteHTTPS{Hsts: true, ForceHttps: true},
			Origin: &pb.SiteOrigin{Protocol: pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_HTTPS.Enum()}}}})
	require.NoError(t, err)
	require.True(t, stored.Stored)
	require.Empty(t, stored.Template.Origin.Servers, "templates never carry origin servers")
	require.False(t, stored.Template.Https.ForceHttps, "force HTTPS stays per site")

	resolved, err := sites.ResolveDefaults(f.ctx, m506Customer, pkg.ID)
	require.NoError(t, err)
	require.Equal(t, areaScope, resolved.Scope)
	_, err = sites.ResolveDefaults(f.ctx, m506Other, pkg.ID)
	require.Error(t, err, "another customer's package is not found")

	// A new site copies the template for fields it leaves unset; set fields win.
	site, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "a.defaults.test"))
	require.NoError(t, err)
	require.EqualValues(t, 120, site.CacheRules[0].GetTtlSeconds())
	require.True(t, site.Https.Hsts)
	require.Equal(t, pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_HTTPS, site.Origin.GetProtocol())
	require.Equal(t, "192.0.2.10", site.Origin.Servers[0].Address)
	explicit := s2Site(pkg, "b.defaults.test")
	explicit.CacheRules = rule(30)
	explicit.Origin.Protocol = pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_HTTP.Enum()
	site2, err := sites.Create(f.ctx, m506Customer, explicit)
	require.NoError(t, err)
	require.EqualValues(t, 30, site2.CacheRules[0].GetTtlSeconds())
	require.Equal(t, pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_HTTP, site2.Origin.GetProtocol())

	// USER beats AREA; deleting it falls back again.
	_, err = sites.UpdateDefaults(f.ctx, m506Customer, &pb.UpdateSiteDefaultsRequest{Defaults: &pb.SiteDefaults{Template: &pb.Site{CacheRules: rule(240)}}})
	require.NoError(t, err)
	site3, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "c.defaults.test"))
	require.NoError(t, err)
	require.EqualValues(t, 240, site3.CacheRules[0].GetTtlSeconds())

	// Existing sites keep their copy.
	again, err := sites.Get(f.ctx, m506Customer, site.Id)
	require.NoError(t, err)
	require.EqualValues(t, 120, again.CacheRules[0].GetTtlSeconds())

	require.NoError(t, sites.DeleteDefaults(f.ctx, m506Customer, &pb.GetSiteDefaultsRequest{}))
	resolved, err = sites.ResolveDefaults(f.ctx, m506Customer, pkg.ID)
	require.NoError(t, err)
	require.Equal(t, areaScope, resolved.Scope)
	mine, err := sites.GetDefaults(f.ctx, m506Customer, &pb.GetSiteDefaultsRequest{})
	require.NoError(t, err)
	require.False(t, mine.Stored)
}
