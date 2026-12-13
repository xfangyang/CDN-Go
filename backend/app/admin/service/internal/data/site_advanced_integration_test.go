//go:build integration

package data

import (
	"bytes"
	"encoding/base64"
	"slices"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// M6-03 / §9.9 高级设置: the tab is stored, gated by the package WebSocket
// feature, counted for R-PKG-17 and published to the node bundle.
func TestM603PostgresSiteAdvanced(t *testing.T) {
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	configs := &NodeConfigRepo{Store: f.dns.repo.Nodes, System: f.dns.repo.System,
		Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}, SiteSnapshotSource{Packages: f.repo}}}
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)

	created, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "www.advanced.test"))
	require.NoError(t, err)
	require.Len(t, created.Advanced.GetRequestHeaders(), 1, "new sites send X-Real-IP")
	require.Equal(t, "$client_ip", created.Advanced.RequestHeaders[0].GetValue())

	advanced := &pb.SiteAdvanced{Websocket: true,
		Hotlink:         &pb.SiteHotlink{Mode: pb.SiteHotlinkMode_SITE_HOTLINK_MODE_ALLOW, Domains: []string{"*.partner.test"}, AllowEmpty: true},
		Redirects:       []*pb.SiteRedirect{{Pattern: "^/old/", Target: "https://www.advanced.test/new", Code: 301}},
		ResponseHeaders: []*pb.SiteHeader{{Name: "X-Served-By", Value: "cdn-go"}},
		ErrorPages:      []*pb.SiteErrorPage{{Code: "404", Html: "<p>TEST ONLY</p>"}}}
	update := func(rev uint64) (*pb.Site, error) {
		return sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: created.Id, Revision: rev,
			Data: &pb.Site{Advanced: advanced}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"advanced"}}})
	}
	_, err = update(created.Revision)
	require.Equal(t, "SITE_WEBSOCKET_NOT_ALLOWED", s2Reason(t, err))

	// Grant the feature on the sold snapshot, then the same change succeeds.
	row, err := f.c.UserPackage.Get(f.ctx, pkg.ID)
	require.NoError(t, err)
	snapshot := &pb.UserPackageSnapshot{}
	require.NoError(t, protojson.Unmarshal(row.PlanSnapshotJSON, snapshot))
	snapshot.Websocket = true
	raw, err := protojson.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, f.c.UserPackage.UpdateOneID(pkg.ID).SetPlanSnapshotJSON(raw).Exec(f.ctx))
	updated, err := update(created.Revision)
	require.NoError(t, err)
	require.True(t, updated.Advanced.GetWebsocket())
	require.Empty(t, updated.Advanced.GetRequestHeaders())

	usage, err := sites.Usage(f.ctx, f.c, pkg.UserID, pkg.ID)
	require.NoError(t, err)
	require.True(t, usage.WebSocket, "R-PKG-17 sees WebSocket in use")

	node, err := nodeRow(f.ctx, f.c, f.nodes[0].ID)
	require.NoError(t, err)
	b, required, err := configs.snapshotInputs(f.ctx, f.c, node, configbundle.Keys{})
	require.NoError(t, err)
	require.Len(t, b.Sites, 1)
	site, err := configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.NotNil(t, site.Advanced)
	require.True(t, site.Advanced.WebSocket)
	require.Equal(t, []string{"*.partner.test"}, site.Advanced.Hotlink.Domains)
	require.Equal(t, "https://www.advanced.test/new", site.Advanced.Redirects[0].Target)
	require.Equal(t, "404", site.Advanced.ErrorPages[0].Code)
	require.True(t, slices.Contains(required, configbundle.SiteAdvancedCapability))
	b.Keys = configbundle.Keys{Day: "2026-12-13", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x55}, 32))} // Test-only key.
	require.NoError(t, b.Validate())

	// Clearing the tab removes the block and the capability requirement.
	advanced = &pb.SiteAdvanced{}
	_, err = update(updated.Revision)
	require.NoError(t, err)
	b, required, err = configs.snapshotInputs(f.ctx, f.c, node, configbundle.Keys{})
	require.NoError(t, err)
	site, err = configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.Nil(t, site.Advanced)
	require.False(t, slices.Contains(required, configbundle.SiteAdvancedCapability))
}
