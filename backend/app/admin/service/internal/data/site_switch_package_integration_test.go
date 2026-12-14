//go:build integration

package data

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// R-SITE-04 切换套餐: the CNAME follows the new package, the quota usage moves
// with the site, and only the owner's own packages qualify.
func TestRSITE04PostgresSwitchPackage(t *testing.T) {
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	first := f.open(t, m506Customer, 72*time.Hour)
	second := f.open(t, m506Customer, 72*time.Hour)
	foreign := f.open(t, m506Other, 72*time.Hour)
	f.publish(t, first)
	mask := &fieldmaskpb.FieldMask{Paths: []string{"userPackageId"}}

	site, err := sites.Create(f.ctx, m506Customer, s2Site(first, "a.switch.test"))
	require.NoError(t, err)
	require.Equal(t, first.CnameFqdn, site.Cname)
	_, err = sites.Create(f.ctx, m506Customer, s2Site(second, "b.switch.test"))
	require.NoError(t, err)

	_, err = sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: site.Id, Revision: site.Revision,
		Data: &pb.Site{UserPackageId: &foreign.ID}, UpdateMask: mask})
	require.Error(t, err, "another customer's package")

	// The target package's website quota counts the moved site.
	s2SetWebsiteLimit(t, f, second, 1, 10)
	second, err = f.c.UserPackage.Get(f.ctx, second.ID)
	require.NoError(t, err)
	_, err = sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: site.Id, Revision: site.Revision,
		Data: &pb.Site{UserPackageId: &second.ID}, UpdateMask: mask})
	require.Equal(t, "SITE_QUOTA_EXCEEDED", s2Reason(t, err))

	s2SetWebsiteLimit(t, f, second, 5, 10)
	moved, err := sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: site.Id, Revision: site.Revision,
		Data: &pb.Site{UserPackageId: &second.ID}, UpdateMask: mask})
	require.NoError(t, err)
	require.Equal(t, second.ID, moved.GetUserPackageId())
	require.Equal(t, second.CnameFqdn, moved.Cname)
	usage, err := siteUsage(f.ctx, f.c, uint64(m506Customer), first.ID, 0)
	require.NoError(t, err)
	require.Zero(t, usage.Websites, "the old package no longer counts the site")
	usage, err = siteUsage(f.ctx, f.c, uint64(m506Customer), second.ID, 0)
	require.NoError(t, err)
	require.EqualValues(t, 2, usage.Websites)
}
