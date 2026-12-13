//go:build integration

package data

import (
	"bytes"
	"encoding/base64"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/configbundle"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// S3 / R-SITE-08, R-SITE-12: a stored website reaches exactly the nodes its
// package is placed on, as a valid schema-2 site; disable and delete follow.
func TestS3PostgresSiteSnapshot(t *testing.T) {
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	configs := &NodeConfigRepo{Store: f.dns.repo.Nodes, System: f.dns.repo.System,
		Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}, SiteSnapshotSource{Packages: f.repo}}}
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)

	snapshot := func(n *ent.Node) configbundle.Bundle {
		t.Helper()
		row, err := nodeRow(f.ctx, f.c, n.ID)
		require.NoError(t, err)
		b, _, err := configs.snapshotInputs(f.ctx, f.c, row, configbundle.Keys{})
		require.NoError(t, err)
		return b
	}
	empty := snapshot(f.nodes[0])
	require.Equal(t, configbundle.SchemaVersion, empty.SchemaVersion)
	require.Empty(t, empty.Sites)

	input := s2Site(pkg, "www.example.test", "*.example.test")
	// S5 / R-SITE-06: the cache tab reaches the node unchanged and in order.
	input.CacheRules = []*pb.SiteCacheRule{{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_SUFFIX, Value: ".css", TtlSeconds: 600, IgnoreQuery: true}}
	created, err := sites.Create(f.ctx, m506Customer, input)
	require.NoError(t, err)
	require.Len(t, created.CacheRules, 1)

	b := snapshot(f.nodes[0])
	require.Equal(t, configbundle.L2SchemaVersion, b.SchemaVersion)
	require.Len(t, b.Sites, 1)
	site, err := configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.Equal(t, []string{"www.example.test", "*.example.test"}, site.Hosts)
	require.Equal(t, []int{80}, site.HTTPPorts)
	require.Empty(t, site.HTTPSPorts, "HTTPS waits for a certificate (S6)")
	require.Equal(t, "192.0.2.10", site.Origin.Address)
	require.Equal(t, "HTTP", site.Origin.Protocol)
	require.Equal(t, "REQUEST_HOST", site.Origin.HostMode)
	require.Empty(t, site.DisableReasons)
	require.Equal(t, []configbundle.CacheRule{{Scope: "SUFFIX", Value: ".css", TTLSeconds: 600, IgnoreQuery: true, Bypass: []configbundle.CacheBypass{}}}, site.Cache.Rules)

	// Replacing the cache tab republishes the new rules.
	created, err = sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: created.Id, Revision: created.Revision, Data: &pb.Site{
		CacheRules: []*pb.SiteCacheRule{{Scope: pb.SiteCacheScope_SITE_CACHE_SCOPE_ALL, TtlSeconds: 60}}},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"cache_rules"}}})
	require.NoError(t, err)
	site, err = configbundle.ParseV2Site(snapshot(f.nodes[0]).Sites[0])
	require.NoError(t, err)
	require.Equal(t, "ALL", site.Cache.Rules[0].Scope)
	require.Equal(t, uint32(60), site.Cache.Rules[0].TTLSeconds)

	// The whole signed bundle stays valid, including the schema-2 node policy.
	b.Keys = configbundle.Keys{Day: "2026-12-12", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))} // Test-only key.
	require.NoError(t, b.Validate())

	// A node outside the package's lines never receives the site.
	require.Empty(t, snapshot(f.nodes[2]).Sites)

	// R-SITE-12: a disabled site stays on the node with its reason.
	disabled, err := sites.SetEnabled(f.ctx, m506Customer, created.Id, created.Revision, false)
	require.NoError(t, err)
	b = snapshot(f.nodes[0])
	require.Len(t, b.Sites, 1)
	site, err = configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.Equal(t, []string{"USER"}, site.DisableReasons)

	// Delete removes the site and the bundle falls back to schema 1.
	require.NoError(t, sites.Delete(f.ctx, m506Customer, created.Id, disabled.Revision))
	b = snapshot(f.nodes[0])
	require.Empty(t, b.Sites)
	require.Equal(t, configbundle.SchemaVersion, b.SchemaVersion)
}
