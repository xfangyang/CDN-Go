//go:build integration

package data

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"

	"github.com/stretchr/testify/require"
)

// R-PKG-13 / R-DNS-07: a manual deletion supersedes an older expiry delete,
// reuses native identity, and leaves the shared A and another package alone.
func TestM510PostgresDeletedPackageCNAMENewEpoch(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	sold := f.open(t, 2101, time.Hour)
	f.publish(t, sold)
	kept := f.open(t, 2102, 72*time.Hour)
	require.NoError(t, f.runPackageJob(t, packageDNSPublish, kept.ID, kept.DNSEpoch))
	f.drain(t)

	shared := f.c.DNSRecordState.Query().Where(dnsrecordstate.KindEQ(dnsrecordstate.KindLINE_A)).OnlyX(ctx)
	soldNative, keptNative := f.cname(t, sold).ProviderRecordID, f.cname(t, kept).ProviderRecordID
	require.NotEmpty(t, soldNative)
	require.NotEmpty(t, keptNative)
	require.NotEmpty(t, shared.ProviderRecordID)
	beforeDeletes := f.dns.provider.deletes
	f.dns.now = sold.CnameDeleteAfter
	require.NoError(t, f.repo.SweepExpiry(ctx))
	require.NoError(t, f.runPackageJob(t, packageDNSCleanup, sold.ID, sold.DNSEpoch))
	old := f.cname(t, sold)
	pkg := f.c.UserPackage.GetX(ctx, sold.ID)
	removed, err := NewPackageDeleteRepo(f.repo, nil).Delete(ctx, biz.PackageDeleteRequest{
		ID: sold.ID, Revision: pkg.Revision, Mode: biz.PackageDeleteOnly,
	}, 88)
	require.NoError(t, err)
	require.Equal(t, pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_CLEANUP_PENDING, removed.GetPackage().GetDnsStatus())

	outdated := f.dns.claim(t)
	require.Equal(t, old.TaskID, outdated.ID)
	var cancelled *biz.TaskCancellation
	require.ErrorAs(t, f.dns.run(t, outdated), &cancelled)
	require.Equal(t, "PACKAGE_DNS_SUPERSEDED", cancelled.Reason)
	require.Equal(t, beforeDeletes, f.dns.provider.deletes)

	require.NoError(t, f.runPackageJob(t, packageDNSCleanup, sold.ID, sold.DNSEpoch+1))
	next := f.cname(t, sold)
	require.Greater(t, next.DesiredGeneration, old.DesiredGeneration)
	require.Equal(t, soldNative, next.ProviderRecordID)
	f.drain(t)
	final := f.cname(t, sold)
	require.Empty(t, final.ProviderRecordID)
	require.Equal(t, final.DesiredGeneration, final.ReadbackGeneration)
	require.Equal(t, beforeDeletes+1, f.dns.provider.deletes)
	require.NotContains(t, f.dns.provider.rows, soldNative)
	require.Contains(t, f.dns.provider.rows, keptNative)
	require.Contains(t, f.dns.provider.rows, shared.ProviderRecordID)
	admin, err := f.repo.Get(ctx, sold.ID)
	require.NoError(t, err)
	require.Equal(t, pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_REMOVED, admin.GetPackage().GetDnsStatus())
}
