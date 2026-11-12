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

// U-085 / R-PKG-03: catalog edits affect future sales. Only a selected
// website_limit sync updates a previously sold snapshot.
func TestM511PostgresWebsiteLimitSnapshot_U085(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	require.Zero(t, f.plan.GetWebsiteLimit())
	legacy := f.open(t, 2101, time.Hour)
	read := func(owner uint32, id uint64) *pb.UserPackage {
		t.Helper()
		item, err := f.repo.GetOwned(ctx, owner, id)
		require.NoError(t, err)
		require.NotNil(t, item.Snapshot)
		return item
	}
	prior := read(2101, legacy.ID)
	require.Zero(t, prior.Snapshot.WebsiteLimit)
	require.NotContains(t, string(legacy.PlanSnapshotJSON), "websiteLimit")

	plan, err := f.catalog.UpdatePlan(ctx, &pb.UpdatePackagePlanRequest{
		Id: f.plan.Id, Revision: f.plan.Revision,
		Data:       &pb.PackagePlan{WebsiteLimit: trans.Ptr(uint32(6)), DomainLimit: trans.Ptr(uint32(15))},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"website_limit", "domain_limit"}},
	})
	require.NoError(t, err)
	loaded, err := f.catalog.GetPlan(ctx, plan.Id)
	require.NoError(t, err)
	require.EqualValues(t, 6, loaded.GetWebsiteLimit())
	require.Zero(t, read(2101, legacy.ID).Snapshot.WebsiteLimit)

	fresh := f.open(t, 2102, time.Hour)
	freshSnapshot := read(2102, fresh.ID).Snapshot
	require.EqualValues(t, 6, freshSnapshot.WebsiteLimit)
	require.EqualValues(t, 15, freshSnapshot.DomainLimit)

	sync := &pb.SyncUserPackageRequest{
		Id: legacy.ID, Revision: legacy.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"website_limit"}},
	}
	synced, err := f.repo.Sync(ctx, sync)
	require.NoError(t, err)
	require.EqualValues(t, 6, synced.Package.Snapshot.WebsiteLimit)
	require.Equal(t, prior.Snapshot.DomainLimit, synced.Package.Snapshot.DomainLimit)
	require.Equal(t, prior.Snapshot.GetPriceMonth(), synced.Package.Snapshot.GetPriceMonth())
	require.Equal(t, prior.ExpiresAt.AsTime(), synced.Package.ExpiresAt.AsTime())
	require.Equal(t, prior.CnameFqdn, synced.Package.CnameFqdn)

	plan, err = f.catalog.UpdatePlan(ctx, &pb.UpdatePackagePlanRequest{
		Id: plan.Id, Revision: plan.Revision,
		Data:       &pb.PackagePlan{WebsiteLimit: trans.Ptr(uint32(0))},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"website_limit"}},
	})
	require.NoError(t, err)
	require.Zero(t, plan.GetWebsiteLimit())
	require.EqualValues(t, 6, read(2101, legacy.ID).Snapshot.WebsiteLimit)
	sync.Revision = synced.Revision
	synced, err = f.repo.Sync(ctx, sync)
	require.NoError(t, err)
	require.Zero(t, synced.Package.Snapshot.WebsiteLimit)
	require.EqualValues(t, 6, read(2102, fresh.ID).Snapshot.WebsiteLimit)
	m501NoDNS(t, f.m403Fixture, f.c)
}
