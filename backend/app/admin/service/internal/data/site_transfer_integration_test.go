//go:build integration

package data

import (
	"slices"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// M6-03 A3 / §9.9 Gzip、上传限制、跨域、访问日志与健康检查: stored on the site,
// returned by the API and published to the node with their capabilities.
func TestM603PostgresSiteTransfer(t *testing.T) {
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	configs := &NodeConfigRepo{Store: f.dns.repo.Nodes, System: f.dns.repo.System,
		Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}, SiteSnapshotSource{Packages: f.repo}}}
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)

	in := s2Site(pkg, "www.transfer.test")
	in.Origin.HealthCheck = &pb.SiteHealthCheck{Path: "/ping"}
	in.Advanced = &pb.SiteAdvanced{Gzip: &pb.SiteGzip{Types: []string{"text/css", "application/json"}}, UploadLimitMb: 100,
		Cors:      &pb.SiteCors{Origins: []string{"https://app.transfer.test"}, Methods: []string{"GET", "PUT"}, Headers: []string{"X-Token"}, Credentials: true, MaxAge: 600},
		AccessLog: &pb.SiteAccessLog{RequestHeaders: true, RequestBody: true, RequestBodyLimitKib: 8}}
	created, err := sites.Create(f.ctx, m506Customer, in)
	require.NoError(t, err)
	require.Equal(t, []string{"text/css", "application/json"}, created.Advanced.GetGzip().GetTypes())
	require.EqualValues(t, 100, created.Advanced.GetUploadLimitMb())
	require.True(t, created.Advanced.GetCors().GetCredentials())
	require.EqualValues(t, 8, created.Advanced.GetAccessLog().GetRequestBodyLimitKib())

	node, err := nodeRow(f.ctx, f.c, f.nodes[0].ID)
	require.NoError(t, err)
	b, required, err := configs.snapshotInputs(f.ctx, f.c, node, configbundle.Keys{})
	require.NoError(t, err)
	site, err := configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.Equal(t, 100, site.Advanced.UploadLimitMB)
	require.Equal(t, []string{"https://app.transfer.test"}, site.Advanced.CORS.Origins)
	require.Equal(t, configbundle.LogOptions{RequestHeaders: true, RequestBody: true, RequestBodyLimitKiB: 8}, site.LogOptions)
	require.True(t, slices.Contains(required, configbundle.SiteTransferCapability))
	require.Equal(t, &configbundle.OriginHealthCheck{Path: "/ping", Statuses: []int{200}}, site.Origin.HealthCheck)
	require.Equal(t, "/ping", created.Origin.GetHealthCheck().GetPath())
	require.True(t, slices.Contains(required, configbundle.OriginHealthCapability))

	// Invalid values are rejected; clearing the tab drops the capability and logs.
	bad := &pb.UpdateSiteRequest{Id: created.Id, Revision: created.Revision,
		Data:       &pb.Site{Advanced: &pb.SiteAdvanced{Cors: &pb.SiteCors{Origins: []string{"*"}, Credentials: true}}},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"advanced"}}}
	_, err = sites.Update(f.ctx, m506Customer, bad)
	require.Equal(t, "SITE_INVALID_TRANSFER", s2Reason(t, err))
	bad.Data.Advanced = &pb.SiteAdvanced{}
	updated, err := sites.Update(f.ctx, m506Customer, bad)
	require.NoError(t, err)
	require.Nil(t, updated.Advanced.GetAccessLog())
	b, required, err = configs.snapshotInputs(f.ctx, f.c, node, configbundle.Keys{})
	require.NoError(t, err)
	site, err = configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.Nil(t, site.Advanced)
	require.Equal(t, configbundle.LogOptions{RequestBodyLimitKiB: 4}, site.LogOptions)
	require.False(t, slices.Contains(required, configbundle.SiteTransferCapability))
}
