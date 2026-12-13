//go:build integration

package data

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// M6-02 批量添加 and M6-05 分组: lines go through the single-site checks;
// groups are per user and survive their sites.
func TestM602PostgresSiteBatchAndGroups(t *testing.T) {
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)

	group, err := sites.CreateGroup(f.ctx, m506Customer, &pb.SiteGroup{Name: " TEST ONLY "})
	require.NoError(t, err)
	require.Equal(t, "TEST ONLY", group.Name)
	_, err = sites.CreateGroup(f.ctx, m506Customer, &pb.SiteGroup{Name: "TEST ONLY"})
	require.Equal(t, "SITE_GROUP_TAKEN", s2Reason(t, err))
	other, err := sites.CreateGroup(f.ctx, 0, &pb.SiteGroup{UserId: trans.Ptr(uint64(m506Other)), Name: "TEST ONLY"})
	require.NoError(t, err, "names are unique per user")

	// Without continue_on_error a format error stops the batch before any write.
	res, err := sites.BatchCreate(f.ctx, m506Customer, &pb.BatchCreateSitesRequest{UserPackageId: pkg.ID,
		Lines: "domain=a.batch.test|ip=192.0.2.10\nbroken line"})
	require.NoError(t, err)
	require.EqualValues(t, 0, res.Created)
	require.Equal(t, "SITE_BATCH_SKIPPED", res.Results[0].Reason)
	require.Equal(t, "SITE_INVALID_BATCH", res.Results[1].Reason)
	require.EqualValues(t, 2, res.Results[1].Line)

	// The first failed create stops the rest.
	res, err = sites.BatchCreate(f.ctx, m506Customer, &pb.BatchCreateSitesRequest{UserPackageId: pkg.ID, GroupId: &group.Id,
		Lines: "domain=a.batch.test,b.batch.test|ip=192.0.2.10\ndomain=a.batch.test|ip=192.0.2.11\ndomain=c.batch.test|ip=192.0.2.12"})
	require.NoError(t, err)
	require.EqualValues(t, 1, res.Created)
	require.EqualValues(t, 2, res.Failed)
	require.NotNil(t, res.Results[0].SiteId)
	require.Equal(t, "SITE_DOMAIN_TAKEN", res.Results[1].Reason)
	require.Equal(t, "SITE_BATCH_SKIPPED", res.Results[2].Reason)

	// continue_on_error reports failures and keeps going; a foreign group is refused per line.
	res, err = sites.BatchCreate(f.ctx, m506Customer, &pb.BatchCreateSitesRequest{UserPackageId: pkg.ID, ContinueOnError: true,
		Lines: "domain=a.batch.test|ip=192.0.2.11\n# comment\ndomain=c.batch.test|ip=192.0.2.12:8080"})
	require.NoError(t, err)
	require.EqualValues(t, 1, res.Created)
	require.EqualValues(t, 3, res.Results[1].Line)
	_, err = sites.BatchCreate(f.ctx, m506Customer, &pb.BatchCreateSitesRequest{UserPackageId: pkg.ID, GroupId: &other.Id,
		Lines: "domain=d.batch.test|ip=192.0.2.13"})
	require.NoError(t, err)
	foreign, err := sites.BatchCreate(f.ctx, m506Customer, &pb.BatchCreateSitesRequest{UserPackageId: pkg.ID, GroupId: &other.Id,
		Lines: "domain=e.batch.test|ip=192.0.2.13"})
	require.NoError(t, err)
	require.Equal(t, "SITE_GROUP_NOT_FOUND", foreign.Results[0].Reason)

	groups, err := sites.ListGroups(f.ctx, m506Customer, 0)
	require.NoError(t, err)
	require.Len(t, groups.Items, 1, "users see only their own groups")
	require.EqualValues(t, 1, groups.Items[0].SiteCount)

	// Moving a site out of the group, then deleting the group, keeps the sites.
	first, err := sites.Get(f.ctx, m506Customer, res.Results[1].GetSiteId())
	require.NoError(t, err)
	moved, err := sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: first.Id, Revision: first.Revision,
		Data: &pb.Site{GroupId: &group.Id}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"groupId"}}})
	require.NoError(t, err)
	require.Equal(t, group.Id, moved.GetGroupId())
	_, err = sites.UpdateGroup(f.ctx, m506Other, &pb.UpdateSiteGroupRequest{Id: group.Id, Name: "x"})
	require.Equal(t, "SITE_GROUP_NOT_FOUND", s2Reason(t, err))
	renamed, err := sites.UpdateGroup(f.ctx, m506Customer, &pb.UpdateSiteGroupRequest{Id: group.Id, Name: "Renamed"})
	require.NoError(t, err)
	require.EqualValues(t, 2, renamed.SiteCount)
	require.NoError(t, sites.DeleteGroup(f.ctx, m506Customer, group.Id))
	after, err := sites.Get(f.ctx, m506Customer, moved.Id)
	require.NoError(t, err)
	require.Nil(t, after.GroupId)
}
