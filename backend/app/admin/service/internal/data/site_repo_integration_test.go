//go:build integration

package data

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/changeoutbox"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func s2Site(pkg *ent.UserPackage, domains ...string) *pb.Site {
	return &pb.Site{UserPackageId: trans.Ptr(pkg.ID), Domains: domains,
		Origin: &pb.SiteOrigin{Servers: []*pb.SiteOriginServer{{Address: "192.0.2.10"}}}}
}

func s2Reason(t *testing.T, err error) string {
	t.Helper()
	require.Error(t, err)
	return kerrors.FromError(err).Reason
}

func s2SetWebsiteLimit(t *testing.T, f *m506Fixture, pkg *ent.UserPackage, websites, domains uint32) {
	t.Helper()
	snapshot, err := soldPackageBaseSnapshot(pkg)
	require.NoError(t, err)
	snapshot.WebsiteLimit, snapshot.DomainLimit = websites, domains
	raw, err := protojson.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, f.c.UserPackage.UpdateOneID(pkg.ID).SetPlanSnapshotJSON(raw).Exec(f.ctx))
}

// S2 / R-SITE-01/03/04/08/10/12, R-PKG-12: website writes through the real repository.
func TestS2PostgresSiteLifecycle(t *testing.T) {
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	mine := f.open(t, m506Customer, 72*time.Hour)
	other := f.open(t, m506Other, 72*time.Hour)

	// R-SITE-03: an invalid domain is reported before an invalid origin.
	bad := s2Site(mine, "bad..domain")
	bad.Origin = &pb.SiteOrigin{}
	require.Equal(t, "SITE_INVALID_DOMAIN", s2Reason(t, func() error { _, e := sites.Create(f.ctx, m506Customer, bad); return e }()))
	bad.Domains = []string{"ok.example.test"}
	require.Equal(t, "SITE_INVALID_ORIGIN", s2Reason(t, func() error { _, e := sites.Create(f.ctx, m506Customer, bad); return e }()))

	// A customer cannot use somebody else's package.
	_, err := sites.Create(f.ctx, m506Customer, s2Site(other, "x.example.test"))
	require.Error(t, err)

	created, err := sites.Create(f.ctx, m506Customer, s2Site(mine, "WWW.Example.test", "*.example.test"))
	require.NoError(t, err)
	require.Equal(t, []string{"www.example.test", "*.example.test"}, created.Domains)
	require.Equal(t, mine.CnameFqdn, created.Cname) // R-SITE-04
	require.Equal(t, pb.SiteStatus_SITE_STATUS_ENABLED, created.Status)
	require.Equal(t, []uint32{80}, created.HttpPorts)

	// R-SITE-08: the write recorded a configuration change in the same transaction.
	placement, err := readPackageConfigPlacement(f.ctx, f.c, mine, f.dns.repo.Nodes.Now())
	require.NoError(t, err)
	nodes, err := placement.nodes(f.ctx, f.c)
	require.NoError(t, err)
	changes := f.c.ChangeOutbox.Query().Where(changeoutbox.ResourceTypeEQ("site")).CountX(f.ctx)
	if len(nodes) > 0 {
		require.Equal(t, 1, changes)
	}

	// R-SITE-01: another user cannot take the same live domain.
	require.Equal(t, "SITE_DOMAIN_TAKEN", s2Reason(t, func() error {
		_, e := sites.Create(f.ctx, m506Other, s2Site(other, "www.example.test"))
		return e
	}()))

	// Ownership isolation in the user portal.
	_, err = sites.Get(f.ctx, m506Other, created.Id)
	require.Equal(t, "SITE_NOT_FOUND", s2Reason(t, err))
	list, err := sites.List(f.ctx, m506Other, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Zero(t, list.Total)
	list, err = sites.List(f.ctx, 0, &paging.PagingRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 1, list.Total)
	// 按域名部分匹配搜索，归属限制照旧。 / Search by part of a domain, still scoped to the owner.
	byDomain := func(owner uint32, value string) uint64 {
		found, e := sites.List(f.ctx, owner, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{
			Query: `{"domain__contains":"` + value + `"}`}})
		require.NoError(t, e)
		return found.Total
	}
	require.EqualValues(t, 1, byDomain(0, "WWW.exam"))
	require.Zero(t, byDomain(0, "nowhere"))
	require.Zero(t, byDomain(m506Other, "example"))

	// R-PKG-12 / U-085: website and domain limits of the package.
	s2SetWebsiteLimit(t, f, mine, 1, 0)
	require.Equal(t, "SITE_QUOTA_EXCEEDED", s2Reason(t, func() error {
		_, e := sites.Create(f.ctx, m506Customer, s2Site(mine, "second.example.test"))
		return e
	}()))
	s2SetWebsiteLimit(t, f, mine, 0, 2)
	require.Equal(t, "SITE_DOMAIN_QUOTA_EXCEEDED", s2Reason(t, func() error {
		_, e := sites.Create(f.ctx, m506Customer, s2Site(mine, "second.example.test"))
		return e
	}()))
	s2SetWebsiteLimit(t, f, mine, 0, 0)

	// Update with a stale revision is refused; a good one bumps the revision.
	_, err = sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: created.Id, Revision: created.Revision + 5,
		Data: &pb.Site{Remark: trans.Ptr("x")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"remark"}}})
	require.Equal(t, "SITE_CONFLICT_REVISION", s2Reason(t, err))
	updated, err := sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: created.Id, Revision: created.Revision,
		Data:       &pb.Site{Domains: []string{"www.example.test", "api.example.test"}, HttpsEnabled: trans.Ptr(true)},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"domains", "https_enabled"}}})
	require.NoError(t, err)
	require.Equal(t, []string{"www.example.test", "api.example.test"}, updated.Domains)
	require.Equal(t, []uint32{443}, updated.HttpsPorts)
	// The removed wildcard is free again.
	_, err = sites.Create(f.ctx, m506Other, s2Site(other, "*.example.test"))
	require.NoError(t, err)

	// R-SITE-12: an admin lock cannot be lifted by the customer.
	locked, err := sites.SetEnabled(f.ctx, 0, updated.Id, updated.Revision, false)
	require.NoError(t, err)
	require.Equal(t, pb.SiteStatus_SITE_STATUS_DISABLED, locked.Status)
	require.Equal(t, []pb.SiteDisableReason{pb.SiteDisableReason_SITE_DISABLE_REASON_ADMIN_LOCK}, locked.DisableReasons)
	still, err := sites.SetEnabled(f.ctx, m506Customer, locked.Id, locked.Revision, true)
	require.NoError(t, err)
	require.Equal(t, pb.SiteStatus_SITE_STATUS_DISABLED, still.Status)
	open, err := sites.SetEnabled(f.ctx, 0, still.Id, still.Revision, true)
	require.NoError(t, err)
	require.Equal(t, pb.SiteStatus_SITE_STATUS_ENABLED, open.Status)

	// Package adapters see the site. / U-085, R-PKG-13
	usage, err := sites.Usage(f.ctx, f.c, uint64(m506Customer), mine.ID)
	require.NoError(t, err)
	require.Equal(t, biz.PackageChangeResourceUsage{Websites: 1, Domains: 2, RootDomains: 1}, usage)
	refs, err := sites.References(f.ctx, f.c, mine.ID)
	require.NoError(t, err)
	require.Len(t, refs, 1)
	require.Equal(t, "www.example.test", refs[0].Name)

	// R-SITE-10: delete releases the domains at once.
	require.NoError(t, sites.Delete(f.ctx, m506Customer, open.Id, open.Revision))
	_, err = sites.Get(f.ctx, 0, open.Id)
	require.Equal(t, "SITE_NOT_FOUND", s2Reason(t, err))
	_, err = sites.Create(f.ctx, m506Other, s2Site(other, "www.example.test"))
	require.NoError(t, err)
}
