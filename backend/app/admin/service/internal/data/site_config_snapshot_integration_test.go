//go:build integration

package data

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/changeoutbox"
	"cdn-go/app/admin/service/internal/data/ent/l2config"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/pkg/configbundle"

	"github.com/stretchr/testify/assert"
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

// M4-06 / §9.4: the line's L2 choice reaches the websites sold on it. The entry node points at
// the pool, the pool node gets the site without pointing anywhere, and only plans with L2 use it.
func TestM406PostgresSiteUsesLineL2(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		t.Run(strconv.FormatBool(allowed), func(t *testing.T) {
			f := newM506(t)
			sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
			configs := &NodeConfigRepo{Store: f.dns.repo.Nodes, System: f.dns.repo.System,
				Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}, SiteSnapshotSource{Packages: f.repo}}}
			require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetL2(allowed).Exec(f.ctx))

			// A second-layer node that belongs to no line, in the pool the package's line selects.
			pool, err := f.c.Node.UpdateOneID(f.nodes[2].ID).SetType(node.TypeL2).SetStatus(node.StatusENABLED).Save(f.ctx)
			require.NoError(t, err)
			config := f.c.L2Config.Create().SetName("FAKE M406 site pool").SetAreaID(pool.AreaID).SetMode(l2config.ModeGLOBAL).
				SetLoadMethod(l2config.LoadMethodROUND_ROBIN).SaveX(f.ctx)
			f.c.L2Member.Create().SetL2ConfigID(config.ID).SetNodeID(pool.ID).SetConditionID(0).SetWeight(1).SaveX(f.ctx)
			require.NoError(t, f.c.LineGroup.UpdateOneID(f.group.Id).SetL2ConfigID(config.ID).Exec(f.ctx))

			pkg := f.open(t, m506Customer, 72*time.Hour)
			f.publish(t, pkg)
			created, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "l2.example.test"))
			require.NoError(t, err)

			snapshot := func(n *ent.Node) configbundle.Bundle {
				t.Helper()
				row, err := nodeRow(f.ctx, f.c, n.ID)
				require.NoError(t, err)
				b, _, err := configs.snapshotInputs(f.ctx, f.c, row, configbundle.Keys{})
				require.NoError(t, err)
				b.Keys = configbundle.Keys{Day: "2026-12-23", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))} // Test-only key.
				require.NoError(t, b.Validate())
				return b
			}
			event := f.c.ChangeOutbox.Query().Where(changeoutbox.ResourceTypeEQ("site"),
				changeoutbox.ResourceIDEQ(strconv.FormatUint(created.Id, 10))).OnlyX(f.ctx)
			// Publishing may over-include; it must never miss a pool node that serves the site.
			if allowed {
				assert.Contains(t, event.NodeIds, pool.ID, "publication targets")
				row := f.c.Site.GetX(f.ctx, created.Id)
				serving, err := siteServingNodes(f.ctx, f.c, row, f.dns.repo.Nodes.Now())
				require.NoError(t, err)
				assert.Contains(t, serving, pool.ID, "cache purge reaches the second layer")
			}

			entry := snapshot(f.nodes[0])
			require.Len(t, entry.Sites, 1)
			site, err := configbundle.ParseV2Site(entry.Sites[0])
			require.NoError(t, err)
			second := snapshot(pool)
			if !allowed {
				assert.Empty(t, site.L2ConfigID)
				assert.Empty(t, second.Sites)
				return
			}
			assert.Equal(t, strconv.FormatUint(config.ID, 10), site.L2ConfigID)
			require.Len(t, second.Sites, 1)
			inner, err := configbundle.ParseV2Site(second.Sites[0])
			require.NoError(t, err)
			assert.Equal(t, []string{"l2.example.test"}, inner.Hosts)
			assert.Empty(t, inner.L2ConfigID, "a second layer never forwards to another one")
			assert.Zero(t, inner.PackageConnectionLimit, "visitor connections are limited at the entry node")
		})
	}
}
