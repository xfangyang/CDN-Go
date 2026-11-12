//go:build integration && m402_review

package data

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/crypto"
	appjwt "cdn-go/pkg/jwt"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

// R-PKG-20: stage a real settled change with a failed first task. The
// isolated Chromium runtime drives the production retry endpoint.
func TestM512SeedBrowserPackageSwitch(t *testing.T) {
	path := os.Getenv("CDN_M512_UI_MANIFEST")
	if path == "" {
		t.Skip("requires the isolated M5-12 browser fixture manifest path")
	}
	_, err := os.Lstat(path)
	require.ErrorIs(t, err, os.ErrNotExist, "seed only into a fresh browser fixture")
	fixture := seedBrowserPackageCatalog(t, "M512", "192.0.2.112")
	ctx, c, base := fixture.ctx, fixture.client, fixture.plan
	require.Zero(t, c.UserPackage.Query().Where(userpackage.NameHasPrefix("FAKE M512 ")).CountX(ctx))
	admin := c.User.Query().Where(user.UsernameEQ("admin"), user.UserTypeEQ(appjwt.UserTypeAdmin),
		user.TenantIDEQ(0), user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil()).OnlyX(ctx)
	owner := c.User.Query().Where(user.UsernameEQ("m207-overview-b"), user.UserTypeEQ(appjwt.UserTypeCustomer),
		user.TenantIDEQ(0), user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil()).OnlyX(ctx)
	keys, ok := fixture.dns.Secrets.(*crypto.Keyring)
	require.True(t, ok)
	finance, err := NewFinanceRepo(c, nil)
	require.NoError(t, err)
	finance.now = fixture.nodes.Now
	purchase := NewPackagePurchaseRepo(fixture.nodes, fixture.dns.PackageDNS, finance,
		NewMarketingRepo(fixture.nodes), NewPackageEntitlementsRepo(fixture.nodes), keys)
	lines := fixture.dns.PackageDNS.lines
	newLine, err := lines.Create(ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{
		Name: trans.Ptr("FAKE M512 next line"), ResolveLabel: trans.Ptr("m512-next"), AreaId: base.AreaId,
	}})
	require.NoError(t, err)
	member := c.Node.Query().Where(node.AreaIDEQ(base.GetAreaId())).OnlyX(ctx)
	_, err = lines.SaveMembers(ctx, &pb.SaveLineMembersRequest{
		Id: newLine.Id, Revision: newLine.Revision, Members: []*pb.LineMemberInput{m403Input(member, "DEFAULT", false)},
	})
	require.NoError(t, err)
	target, err := fixture.catalog.CreatePlan(ctx, &pb.CreatePackagePlanRequest{Data: &pb.PackagePlan{
		Name: trans.Ptr("FAKE M512 next plan"), GroupId: base.GroupId, AreaId: base.AreaId, Enabled: trans.Ptr(true),
		SaleScope: trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC), RootDomainId: base.RootDomainId,
		LineGroupId: &newLine.Id, TrafficQuotaBytes: base.TrafficQuotaBytes, PriceMonth: trans.Ptr("7.25"),
	}})
	require.NoError(t, err)
	const name = "FAKE M512 switch retry"
	assigned, err := purchase.Assign(ctx, admin.ID, &pb.AdminAssignPackageRequest{
		UserId: uint64(owner.ID), PlanId: base.Id, Name: name, Period: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH,
	})
	require.NoError(t, err)
	packageID := assigned.Package.Package.Id
	repo := NewPackageChangeRepo(purchase, nil, fixture.dns.PackageDNS)
	actor := PackageChangeActor{OperatorID: admin.ID}
	preview, err := repo.Preview(ctx, actor, PackageChangeRequest{UserPackageID: packageID, TargetPlanID: target.Id, Waive: true})
	require.NoError(t, err)
	var result *PackageChangeResult
	require.NoError(t, fixture.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		value, err := repo.ApplyTx(ctx, tx, actor, m511Confirm(preview))
		if err != nil {
			return err
		}
		change, err := tx.PackageChange.Get(ctx, value.Change.ID)
		if err != nil {
			return err
		}
		if err = tx.Outbox.UpdateOneID(change.SwitchJobID).SetStatus(outbox.StatusFAILED).
			SetFirstFailedAt(fixture.nodes.Now()).SetLastError("TEST_ONLY_FIRST_ATTEMPT").Exec(ctx); err != nil {
			return err
		}
		err = tx.PackageChange.UpdateOne(change).SetStatus(packagechange.StatusFAILED).
			SetLastError("PACKAGE_SWITCH_RETRY_DEADLINE").Exec(ctx)
		result = value
		return err
	}))
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	require.NoError(t, err)
	manifest := map[string]string{
		"packageId":   strconv.FormatUint(packageID, 10),
		"changeId":    strconv.FormatUint(result.Change.ID, 10),
		"orderId":     strconv.FormatUint(result.Order.Id, 10),
		"packageName": name,
	}
	require.NoError(t, errors.Join(json.NewEncoder(file).Encode(manifest), file.Close()))
}
