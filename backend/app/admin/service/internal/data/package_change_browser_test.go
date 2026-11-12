//go:build integration && m402_review

package data

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/crypto"
	appjwt "cdn-go/pkg/jwt"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

type m511BrowserSubject struct {
	ID           string `json:"id"`
	Owner        string `json:"owner"`
	Name         string `json:"name"`
	CNAME        string `json:"cname"`
	SourcePlanID string `json:"sourcePlanId"`
	TargetPlanID string `json:"targetPlanId"`
	TargetName   string `json:"targetName"`
}

// M5-11 / R-PKG-16–19: use real assignments and linked immutable orders.
// Chromium performs both changes against the existing isolated master.
func TestM511SeedBrowserPackageChange(t *testing.T) {
	path := os.Getenv("CDN_M511_UI_MANIFEST")
	if path == "" {
		t.Skip("requires the isolated M5-11 browser fixture manifest path")
	}
	_, err := os.Lstat(path)
	require.ErrorIs(t, err, os.ErrNotExist, "seed only into a fresh browser fixture")

	fixture := seedBrowserPackageCatalog(t, "M511", "192.0.2.111")
	ctx, client := fixture.ctx, fixture.client
	require.Zero(t, client.UserPackage.Query().Where(userpackage.NameHasPrefix("FAKE M511 ")).CountX(ctx))
	admin := client.User.Query().Where(user.UsernameEQ("admin"), user.UserTypeEQ(appjwt.UserTypeAdmin),
		user.TenantIDEQ(0), user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil()).OnlyX(ctx)
	keys, ok := fixture.dns.Secrets.(*crypto.Keyring)
	require.True(t, ok)
	finance, err := NewFinanceRepo(client, nil)
	require.NoError(t, err)
	finance.now = fixture.nodes.Now
	purchase := NewPackagePurchaseRepo(fixture.nodes, fixture.dns.PackageDNS, finance,
		NewMarketingRepo(fixture.nodes), NewPackageEntitlementsRepo(fixture.nodes), keys)

	seed := func(username, name, targetName, price string) m511BrowserSubject {
		t.Helper()
		owner := client.User.Query().Where(user.UsernameEQ(username), user.UserTypeEQ(appjwt.UserTypeCustomer),
			user.TenantIDEQ(0), user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil()).OnlyX(ctx)
		base := fixture.plan
		target, err := fixture.catalog.CreatePlan(ctx, &pb.CreatePackagePlanRequest{Data: &pb.PackagePlan{
			Name: &targetName, GroupId: base.GroupId, AreaId: base.AreaId, Enabled: trans.Ptr(true),
			SaleScope: trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC), RootDomainId: base.RootDomainId,
			LineGroupId: base.LineGroupId, BackupLineGroupId: base.BackupLineGroupId,
			TrafficQuotaBytes: base.TrafficQuotaBytes, PriceMonth: &price,
		}})
		require.NoError(t, err)
		assigned, err := purchase.Assign(ctx, admin.ID, &pb.AdminAssignPackageRequest{
			UserId: uint64(owner.ID), PlanId: base.Id, Name: name, Period: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH,
		})
		require.NoError(t, err)
		require.Equal(t, pb.UserPackageTermSource_USER_PACKAGE_TERM_SOURCE_ADMIN, assigned.Term.Source)
		require.Equal(t, "0", assigned.Term.Amount)
		require.Equal(t, assigned.Order.Id, assigned.Term.OrderId)
		require.Equal(t, pb.OrderStatus_ORDER_STATUS_PAID, assigned.Order.Status)
		require.Equal(t, pb.UserPackageStatus_USER_PACKAGE_STATUS_ACTIVE, assigned.Package.Package.Status)
		return m511BrowserSubject{
			ID: strconv.FormatUint(assigned.Package.Package.Id, 10), Owner: strconv.FormatUint(uint64(owner.ID), 10),
			Name: assigned.Package.Package.Name, CNAME: assigned.Package.Package.CnameFqdn,
			SourcePlanID: strconv.FormatUint(base.Id, 10), TargetPlanID: strconv.FormatUint(target.Id, 10), TargetName: targetName,
		}
	}
	manifest := struct {
		User  m511BrowserSubject `json:"user"`
		Admin m511BrowserSubject `json:"admin"`
	}{
		User:  seed("m207-overview-a", "FAKE M511 customer change", "FAKE M511 zero target", "0"),
		Admin: seed("m207-overview-b", "FAKE M511 administrator change", "FAKE M511 paid target", "60"),
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	require.NoError(t, err)
	writeErr := json.NewEncoder(file).Encode(manifest)
	require.NoError(t, errors.Join(writeErr, file.Close()))
}
