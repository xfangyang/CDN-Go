//go:build integration

package data

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/balancetxn"
	"cdn-go/app/admin/service/internal/data/ent/changeoutbox"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/packageusagequota"
	"cdn-go/app/admin/service/internal/data/ent/userpackageterm"
	"cdn-go/pkg/dnsprovider"
	"cdn-go/pkg/money"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

var m511Customer = PackageChangeActor{OperatorID: m506Customer, CustomerID: m506Customer}

func m511Start(t *testing.T, f *m506Fixture, price, credit string) (*pb.PackagePurchaseResult, time.Time) {
	t.Helper()
	start := time.Date(time.Now().UTC().Year()+1, time.April, 1, 0, 0, 0, 0, time.UTC)
	f.dns.now = start
	f.setPrice(t, price)
	if credit != "" {
		f.credit(t, m506Customer, credit)
	}
	bought := f.buy(t, m506Customer, f.selection())
	require.True(t, bought.Term.EndsAt.AsTime().Equal(start.Add(30*24*time.Hour)))
	return bought, start
}

func m511Plan(t *testing.T, f *m506Fixture, name, price string, primary uint64, backup *uint64, quota int64) *pb.PackagePlan {
	t.Helper()
	input := m501Plan(f.m403Fixture, f.plan.GetGroupId())
	input.Data.Name, input.Data.PriceMonth, input.Data.PriceYear = &name, &price, nil
	input.Data.LineGroupId, input.Data.BackupLineGroupId = &primary, backup
	input.Data.SaleScope = trans.Ptr(pb.PackageSaleScope_PACKAGE_SALE_SCOPE_PUBLIC)
	input.Data.TrafficQuotaBytes = &quota
	plan, err := f.catalog.CreatePlan(f.ctx, input)
	require.NoError(t, err)
	return plan
}

func m511Preview(t *testing.T, f *m506Fixture, repo *PackageChangeRepo, actor PackageChangeActor, packageID, targetID uint64, waive bool) *PackageChangePreview {
	t.Helper()
	preview, err := repo.Preview(f.ctx, actor, PackageChangeRequest{UserPackageID: packageID, TargetPlanID: targetID, Waive: waive})
	require.NoError(t, err)
	return preview
}

func m511Confirm(preview *PackageChangePreview) PackageChangeRequest {
	return PackageChangeRequest{UserPackageID: preview.UserPackageID, TargetPlanID: preview.TargetPlanID,
		Revision: preview.Revision, Waive: preview.Quote.Waived, Confirmation: preview.Confirmation}
}

func m511Apply(f *m506Fixture, repo *PackageChangeRepo, actor PackageChangeActor, request PackageChangeRequest) (*PackageChangeResult, error) {
	return financeTransaction(f.ctx, f.finance.client, func(ctx context.Context, tx *ent.Tx) (*PackageChangeResult, error) {
		return repo.ApplyTx(ctx, tx, actor, request)
	})
}

type m511FixedUsage struct {
	usage biz.PackageChangeResourceUsage
}

func (m511FixedUsage) ReferenceTables() []string { return nil }
func (r m511FixedUsage) Usage(context.Context, *ent.Client, uint64, uint64) (biz.PackageChangeResourceUsage, error) {
	return r.usage, nil
}

// R-PKG-18/19 / U-084/085: each change consumes the recorded previous
// valuation, while the package identity, original expiry and grants persist.
func TestM511PostgresPackageChangeChargesRefundsAndWaives(t *testing.T) {
	f := newM506(t)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetTrafficQuotaBytes(100).Exec(f.ctx))
	bought, start := m511Start(t, f, "30", "100")
	pkgID := bought.Term.UserPackageId
	upgrade, err := f.purchase.entitlements.CreateUpgradePack(f.ctx, &pb.CreateUpgradePackRequest{Data: &pb.UpgradePack{
		Name: "TEST ONLY M511 custom CC", Type: pb.UpgradePackType_UPGRADE_PACK_TYPE_CUSTOM_CC,
		Quantity: 1, Price: "2", PlanIds: []uint64{f.plan.Id}, Enabled: trans.Ptr(true),
	}})
	require.NoError(t, err)
	grant := f.buy(t, m506Customer, &pb.PackagePurchaseSelection{Category: pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK,
		UserPackageId: pkgID, PackId: upgrade.Id})
	high := m511Plan(t, f, "TEST ONLY M511 higher", "60", f.group.Id, &f.backup.Id, 200)
	low := m511Plan(t, f, "TEST ONLY M511 lower", "15", f.group.Id, &f.backup.Id, 100)
	f.dns.now = start.Add(10 * 24 * time.Hour)
	billing := &m507BillingFixture{m506Fixture: f, packageID: pkgID}
	billing.writeUsage(t, pkgID, 51101, f.dns.now.Add(-time.Minute), 100)
	billing.sweepUsage(t)
	before := f.c.UserPackage.GetX(f.ctx, pkgID)
	require.Contains(t, before.DisableReasons, "TRAFFIC_EXHAUSTED")
	require.EqualValues(t, 100, before.UsedBytes)

	repo := NewPackageChangeRepo(f.purchase, m511FixedUsage{biz.PackageChangeResourceUsage{CustomCC: true}}, nil)
	preview := m511Preview(t, f, repo, m511Customer, pkgID, high.Id, false)
	require.Empty(t, preview.Violations, "existing CUSTOM_CC remains effective across the target plan")
	require.Equal(t, "20", preview.Quote.RemainingValue.String())
	require.Equal(t, "40", preview.Quote.NewCost.String())
	require.Equal(t, "20", preview.Quote.ChargedAmount.String())
	require.Equal(t, bought.Term.Id, preview.Quote.BasisTermID)
	require.NotEmpty(t, preview.Confirmation)
	f.dns.now = f.dns.now.Add(time.Microsecond) // Same cents can be confirmed after clock progress.
	up, err := m511Apply(f, repo, m511Customer, m511Confirm(preview))
	require.NoError(t, err)
	require.Equal(t, "20", up.Order.PayableAmount)
	require.Equal(t, "40", up.Term.Amount)
	require.Equal(t, pb.UserPackageTermSource_USER_PACKAGE_TERM_SOURCE_CHANGE, up.Term.Source)
	require.Equal(t, packagechange.StatusCOMPLETED, up.Change.Status)
	require.Equal(t, before.Revision+1, up.Package.Revision)
	require.EqualValues(t, 100, up.Package.Package.UsedBytes)
	require.Equal(t, pb.UserPackageStatus_USER_PACKAGE_STATUS_ACTIVE, up.Package.Package.Status)
	require.Equal(t, before.CnameFqdn, up.Package.Package.CnameFqdn)
	require.Equal(t, before.ExpiresAt.UTC(), up.Package.Package.ExpiresAt.AsTime())
	require.Equal(t, f.dns.now, f.c.UserPackageTerm.GetX(f.ctx, bought.Term.Id).ClosedAt.UTC())
	debit := f.c.BalanceTxn.Query().Where(balancetxn.OrderIDEQ(up.Order.Id)).OnlyX(f.ctx)
	require.Equal(t, balancetxn.TypePURCHASE, debit.Type)
	require.Equal(t, "-20", debit.Amount.String())
	f.balance(t, m506Customer, "48")
	quota := f.c.PackageUsageQuota.Query().Where(packageusagequota.UserPackageIDEQ(pkgID),
		packageusagequota.EffectiveAtEQ(f.dns.now)).OnlyX(f.ctx)
	require.EqualValues(t, 200, quota.BaseBytes)

	f.dns.now = start.Add(11 * 24 * time.Hour)
	preview = m511Preview(t, f, repo, m511Customer, pkgID, low.Id, false)
	require.Equal(t, up.Term.Id, preview.Quote.BasisTermID, "read the previously settled CHANGE order's nominal period")
	require.Equal(t, "38", preview.Quote.RemainingValue.String())
	require.Equal(t, "9.5", preview.Quote.NewCost.String())
	require.Equal(t, "28.5", preview.Quote.RefundedAmount.String())
	down, err := m511Apply(f, repo, m511Customer, m511Confirm(preview))
	require.NoError(t, err)
	require.Equal(t, "0", down.Order.PayableAmount)
	require.Equal(t, "9.5", down.Term.Amount)
	refund := f.c.BalanceTxn.Query().Where(balancetxn.OrderIDEQ(down.Order.Id)).OnlyX(f.ctx)
	require.Equal(t, balancetxn.TypeREFUND, refund.Type)
	require.Equal(t, "28.5", refund.Amount.String())
	f.balance(t, m506Customer, "76.5")

	f.dns.now = start.Add(12 * 24 * time.Hour)
	admin := PackageChangeActor{OperatorID: f.admin}
	preview = m511Preview(t, f, repo, admin, pkgID, high.Id, true)
	require.Equal(t, "27", preview.Quote.Difference.String())
	require.Equal(t, "0", preview.Quote.ChargedAmount.String())
	waived, err := m511Apply(f, repo, admin, m511Confirm(preview))
	require.NoError(t, err)
	require.Equal(t, "9", waived.Term.Amount)
	require.True(t, waived.Change.Waived)
	require.Zero(t, f.c.BalanceTxn.Query().Where(balancetxn.OrderIDEQ(waived.Order.Id)).CountX(f.ctx))
	f.balance(t, m506Customer, "76.5")
	require.Equal(t, pkgID, f.c.UserUpgradePack.GetX(f.ctx, grant.EntitlementId).UserPackageID)
	require.Equal(t, 1, f.c.UserPackageTerm.Query().Where(userpackageterm.UserPackageIDEQ(pkgID), userpackageterm.ClosedAtIsNil()).CountX(f.ctx))
	terms, count, err := repo.Terms(f.ctx, m511Customer, pkgID, 1, 2)
	require.NoError(t, err)
	require.Len(t, terms, 2)
	require.EqualValues(t, 4, count)
	changes, count, err := repo.Changes(f.ctx, m511Customer, pkgID, 0, 1)
	require.NoError(t, err)
	require.EqualValues(t, 3, count)
	require.Len(t, changes, 1)
	require.Equal(t, waived.Change.ID, changes[0].ID)

	var snapshot packageChangeOrderSnapshot
	require.NoError(t, json.Unmarshal(f.c.Order.GetX(f.ctx, waived.Order.Id).SnapshotJSON, &snapshot))
	require.NotNil(t, snapshot.Change)
	require.Equal(t, f.dns.now, snapshot.Change.CalculatedAt)
	require.Equal(t, down.Term.Id, snapshot.Change.BasisTermID)
	require.Equal(t, "MONTH", snapshot.Period)
}

type m511SiteUsage struct{}

func (m511SiteUsage) ReferenceTables() []string { return []string{"cdn_site_m511_fixture"} }
func (m511SiteUsage) Usage(ctx context.Context, client *ent.Client, owner, packageID uint64) (_ biz.PackageChangeResourceUsage, err error) {
	rows, err := client.QueryContext(ctx, "SELECT user_id FROM cdn_site_m511_fixture WHERE user_package_id=$1", packageID)
	if err != nil {
		return biz.PackageChangeResourceUsage{}, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var usage biz.PackageChangeResourceUsage
	for rows.Next() {
		var userID uint64
		if err = rows.Scan(&userID); err != nil {
			return usage, err
		}
		if userID != owner {
			return usage, biz.PackageDeleteError(biz.PackageDeleteReasonReferenceUnavailable)
		}
		usage.Websites++
	}
	return usage, rows.Err()
}

func m511Exec(t *testing.T, f *m506Fixture, query string, args ...any) {
	t.Helper()
	require.NoError(t, f.dns.repo.Nodes.transaction(f.ctx, func(ctx context.Context, tx *ent.Tx) error {
		_, err := tx.Client().ExecContext(ctx, query, args...)
		return err
	}))
}

// U-084/085: balance, ownership, resource usage and the signed cent amounts
// are rechecked before any term, order, or entitlement changes.
func TestM511PostgresPackageChangeRejectsStaleQuoteAndResources(t *testing.T) {
	f := newM506(t)
	bought, start := m511Start(t, f, "10", "10")
	pkgID := bought.Term.UserPackageId
	target := m511Plan(t, f, "TEST ONLY M511 limited", "30", f.group.Id, &f.backup.Id, 1000)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(target.Id).SetWebsiteLimit(1).Exec(f.ctx))
	m511Exec(t, f, `CREATE TABLE cdn_site_m511_fixture (id BIGINT PRIMARY KEY, user_id BIGINT NOT NULL, user_package_id BIGINT NOT NULL)`)
	repo := NewPackageChangeRepo(f.purchase, m511SiteUsage{}, nil)
	preview := m511Preview(t, f, repo, m511Customer, pkgID, target.Id, false)
	require.NotEmpty(t, preview.Confirmation)
	request := m511Confirm(preview)
	before := f.counts()
	_, err := m511Apply(f, repo, m511Customer, request)
	require.True(t, pb.IsFinanceErrorReasonInsufficientBalance(err), err)
	require.Equal(t, before, f.counts())

	f.credit(t, m506Customer, "100")
	before = f.counts()
	f.dns.now = start.Add(24 * time.Hour)
	_, err = m511Apply(f, repo, m511Customer, request)
	var changed *PackageChangeQuoteChangedError
	require.ErrorAs(t, err, &changed)
	require.NotEmpty(t, changed.Preview.Confirmation)
	require.NotEqual(t, preview.Quote.ChargedAmount.String(), changed.Preview.Quote.ChargedAmount.String())
	require.Equal(t, before, f.counts())

	request = m511Confirm(changed.Preview)
	m511Exec(t, f, "INSERT INTO cdn_site_m511_fixture VALUES (1,$1,$2),(2,$1,$2)", uint64(m506Customer), pkgID)
	_, err = m511Apply(f, repo, m511Customer, request)
	var unsupported *PackageChangeResourceError
	require.ErrorAs(t, err, &unsupported)
	require.Equal(t, []biz.PackageChangeViolation{{Resource: "WEBSITES", Used: 2, Limit: 1}}, unsupported.Violations)
	blocked := m511Preview(t, f, repo, m511Customer, pkgID, target.Id, false)
	require.Equal(t, unsupported.Violations, blocked.Violations)
	require.Empty(t, blocked.Confirmation)
	require.Equal(t, before, f.counts())

	_, err = repo.Preview(f.ctx, PackageChangeActor{OperatorID: m506Other, CustomerID: m506Other}, request)
	require.Equal(t, "USER_PACKAGE_NOT_FOUND", kerrors.Reason(err))
	request.Waive = true
	_, err = repo.Preview(f.ctx, m511Customer, request)
	require.Equal(t, "PACKAGE_CHANGE_INVALID_REQUEST", kerrors.Reason(err))
	request.Waive = false
	_, err = NewPackageChangeRepo(f.purchase, nil, nil).Preview(f.ctx, m511Customer, request)
	require.Equal(t, biz.PackageDeleteReasonReferenceUnavailable, kerrors.Reason(err))

	// Actual immutable calendar renewal and administrator-day orders establish
	// the nominal period, even though both new terms start in the future.
	m511Exec(t, f, "DELETE FROM cdn_site_m511_fixture WHERE user_package_id=$1", pkgID)
	sourceQuarter, err := money.Parse("60")
	require.NoError(t, err)
	targetQuarter, err := money.Parse("90")
	require.NoError(t, err)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetPriceQuarter(sourceQuarter).Exec(f.ctx))
	require.NoError(t, f.c.PackagePlan.UpdateOneID(target.Id).SetPriceQuarter(targetQuarter).Exec(f.ctx))
	renewed := f.buy(t, m506Customer, &pb.PackagePurchaseSelection{Category: pb.MarketingCategory_MARKETING_CATEGORY_RENEW,
		UserPackageId: pkgID, Period: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER})
	_, err = f.purchase.Extend(f.ctx, f.admin, &pb.AdminExtendPackageRequest{
		Id: pkgID, Revision: f.c.UserPackage.GetX(f.ctx, pkgID).Revision, Days: 3,
	})
	require.NoError(t, err)
	current := m511Preview(t, f, repo, m511Customer, pkgID, target.Id, false)
	require.Len(t, current.Quote.Terms, 3)
	require.Equal(t, pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED, current.Quote.Terms[0].Period)
	require.Equal(t, pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER, current.Quote.Period)
	require.Equal(t, renewed.Term.Id, current.Quote.BasisTermID)
	require.Equal(t, "69.67", current.Quote.RemainingValue.String())
}

type m511Switch struct {
	target uint64
	fail   bool
}

func (s *m511Switch) BeginTx(ctx context.Context, tx *ent.Tx, change *ent.PackageChange) error {
	if err := RecordConfigChangeTx(ctx, tx, "package_change", change.ID, "TEST_ONLY_M511_SWITCH", []uint64{s.target}, change.CreatedAt); err != nil {
		return err
	}
	if s.fail {
		return errors.New("TEST_ONLY_M511_SWITCH_ROLLBACK")
	}
	return nil
}

// R-PKG-20/U-087: removal uses ordinary withdrawal; adding or changing
// a backup waits for the switcher while the CNAME and DNS epoch remain stable.
func TestM511PostgresPackageChangeSwitchHandoff(t *testing.T) {
	f := newM506(t)
	bought, _ := m511Start(t, f, "0", "")
	pkgID := bought.Term.UserPackageId
	withoutBackup := m511Plan(t, f, "TEST ONLY M511 remove backup", "0", f.group.Id, nil, 100)
	withBackup := m511Plan(t, f, "TEST ONLY M511 add backup", "0", f.group.Id, &f.backup.Id, 100)
	primary := m511Plan(t, f, "TEST ONLY M511 new primary", "0", f.backup.Id, nil, 100)
	defaultRepo := NewPackageChangeRepo(f.purchase, nil, nil)
	candidates, total, err := defaultRepo.Candidates(f.ctx, m511Customer, pkgID, 0, 10)
	require.NoError(t, err)
	require.EqualValues(t, len(candidates), total)
	available := map[uint64]PackageChangeCandidate{}
	for _, candidate := range candidates {
		available[candidate.Plan.ID] = candidate
	}
	require.True(t, available[withoutBackup.Id].Available)
	require.Equal(t, PackageChangeModeNone, available[withoutBackup.Id].Mode)
	require.False(t, available[primary.Id].Available)
	require.Equal(t, PackageChangeModePrimary, available[primary.Id].Mode)

	preview := m511Preview(t, f, defaultRepo, m511Customer, pkgID, withoutBackup.Id, false)
	removed, err := m511Apply(f, defaultRepo, m511Customer, m511Confirm(preview))
	require.NoError(t, err)
	require.Equal(t, packagechange.StatusCOMPLETED, removed.Change.Status)
	require.True(t, removed.Change.LineChanged)
	events := f.c.ChangeOutbox.Query().Where(changeoutbox.ResourceIDEQ(strconv.FormatUint(pkgID, 10)),
		changeoutbox.ReasonEQ("PACKAGE_CHANGED")).AllX(f.ctx)
	require.Len(t, events, 1)
	require.ElementsMatch(t, []uint64{f.nodes[0].ID, f.nodes[1].ID}, events[0].NodeIds, "old backup must receive withdrawal")
	_, err = defaultRepo.Preview(f.ctx, m511Customer, PackageChangeRequest{UserPackageID: pkgID, TargetPlanID: withBackup.Id})
	require.Equal(t, "PACKAGE_CHANGE_SWITCH_UNAVAILABLE", kerrors.Reason(err))

	switcher := &m511Switch{target: f.nodes[1].ID, fail: true}
	repo := NewPackageChangeRepo(f.purchase, nil, switcher)
	f.dns.now = f.dns.now.Add(time.Second)
	preview = m511Preview(t, f, repo, m511Customer, pkgID, withBackup.Id, false)
	require.Equal(t, PackageChangeModeBackup, preview.Mode)
	before := f.c.UserPackage.GetX(f.ctx, pkgID)
	counts := f.counts()
	_, err = m511Apply(f, repo, m511Customer, m511Confirm(preview))
	require.ErrorContains(t, err, "TEST_ONLY_M511_SWITCH_ROLLBACK")
	require.Equal(t, counts, f.counts())
	require.Equal(t, before.PlanID, f.c.UserPackage.GetX(f.ctx, pkgID).PlanID)
	require.Equal(t, 1, f.c.PackageChange.Query().CountX(f.ctx))
	switcher.fail = false
	staged, err := m511Apply(f, repo, m511Customer, m511Confirm(preview))
	require.NoError(t, err)
	require.Equal(t, packagechange.StatusPUBLISHING, staged.Change.Status)
	require.Nil(t, staged.Change.OldBackupLineGroupID)
	require.NotNil(t, staged.Change.NewBackupLineGroupID)
	require.Equal(t, f.backup.Id, *staged.Change.NewBackupLineGroupID)
	require.Equal(t, staged.Change.OldLineFqdn, staged.Change.NewLineFqdn)
	require.Equal(t, before.DNSEpoch, f.c.UserPackage.GetX(f.ctx, pkgID).DNSEpoch)
	require.NoError(t, f.c.PackageChange.UpdateOneID(staged.Change.ID).SetStatus(packagechange.StatusFAILED).Exec(f.ctx))
	_, err = repo.Preview(f.ctx, m511Customer, PackageChangeRequest{UserPackageID: pkgID, TargetPlanID: primary.Id})
	require.Equal(t, "PACKAGE_CHANGE_IN_PROGRESS", kerrors.Reason(err))

	other := f.buy(t, m506Other, f.selection())
	otherID := other.Term.UserPackageId
	original := f.c.UserPackage.GetX(f.ctx, otherID)
	actor := PackageChangeActor{OperatorID: m506Other, CustomerID: m506Other}
	preview = m511Preview(t, f, repo, actor, otherID, primary.Id, false)
	changed, err := m511Apply(f, repo, actor, m511Confirm(preview))
	require.NoError(t, err)
	require.EqualValues(t, PackageChangeModePrimary, changed.Change.Mode)
	require.Equal(t, original.LineFqdn, changed.Change.OldLineFqdn)
	require.NotEqual(t, original.LineFqdn, changed.Change.NewLineFqdn)
	sold := f.c.UserPackage.GetX(f.ctx, otherID)
	require.Equal(t, original.DNSEpoch+1, sold.DNSEpoch)
	require.Equal(t, original.CnameEpoch, sold.CnameEpoch)
	require.Equal(t, original.CnameFqdn, sold.CnameFqdn)
}

// R-PKG-16 and R-FIN-08: concurrently confirmed transitions on one sold
// package produce one live change and only the winner's charge.
func TestM511PostgresPackageChangeConcurrentSwitch(t *testing.T) {
	f := newM506(t)
	bought, _ := m511Start(t, f, "0", "100")
	pkgID := bought.Term.UserPackageId
	first := m511Plan(t, f, "TEST ONLY M511 first concurrent", "20", f.backup.Id, nil, 100)
	second := m511Plan(t, f, "TEST ONLY M511 second concurrent", "20", f.backup.Id, nil, 100)
	repo := NewPackageChangeRepo(f.purchase, nil, &m511Switch{target: f.nodes[1].ID})
	a := m511Confirm(m511Preview(t, f, repo, m511Customer, pkgID, first.Id, false))
	b := m511Confirm(m511Preview(t, f, repo, m511Customer, pkgID, second.Id, false))
	start := make(chan struct{})
	outcomes := make(chan error, 2)
	for _, request := range []PackageChangeRequest{a, b} {
		go func() {
			<-start
			_, err := m511Apply(f, repo, m511Customer, request)
			outcomes <- err
		}()
	}
	close(start)
	var accepted, conflicted int
	for range 2 {
		err := <-outcomes
		if err == nil {
			accepted++
			continue
		}
		require.Equal(t, "PACKAGE_CHANGE_IN_PROGRESS", kerrors.Reason(err))
		conflicted++
	}
	require.Equal(t, 1, accepted)
	require.Equal(t, 1, conflicted)
	change := f.c.PackageChange.Query().Where(packagechange.UserPackageIDEQ(pkgID)).OnlyX(f.ctx)
	require.Equal(t, packagechange.StatusPUBLISHING, change.Status)
	debit := f.c.BalanceTxn.Query().Where(balancetxn.OrderIDEQ(change.OrderID)).OnlyX(f.ctx)
	require.Equal(t, "-20", debit.Amount.String())
	f.balance(t, m506Customer, "80")
}

// U-089: the provider is needed only for new delivery targets, both before
// issuing a quote and before any settlement using that quote.
func TestM511PostgresPackageChangeDNSReadBoundary(t *testing.T) {
	f := newM506(t)
	bought, _ := m511Start(t, f, "0", "100")
	pkgID := bought.Term.UserPackageId
	same := m511Plan(t, f, "TEST ONLY M511 provider outage same", "0", f.group.Id, &f.backup.Id, 100)
	remove := m511Plan(t, f, "TEST ONLY M511 provider outage remove", "0", f.group.Id, nil, 100)
	add := m511Plan(t, f, "TEST ONLY M511 provider outage add", "30", f.group.Id, &f.backup.Id, 100)
	primary := m511Plan(t, f, "TEST ONLY M511 provider outage primary", "30", f.backup.Id, nil, 100)
	repo := NewPackageChangeRepo(f.purchase, nil, &m511Switch{target: f.nodes[1].ID})
	available := f.dns.repo.BuildProvider
	unavailable := func(dnsprovider.Config) (dnsprovider.Provider, error) {
		return nil, &dnsprovider.Error{Kind: dnsprovider.Transport}
	}
	f.dns.repo.BuildProvider = unavailable
	for _, target := range []*pb.PackagePlan{same, remove} {
		preview := m511Preview(t, f, repo, m511Customer, pkgID, target.Id, false)
		require.Equal(t, PackageChangeModeNone, preview.Mode)
		result, err := m511Apply(f, repo, m511Customer, m511Confirm(preview))
		require.NoError(t, err)
		require.Equal(t, packagechange.StatusCOMPLETED, result.Change.Status)
		f.dns.now = f.dns.now.Add(time.Second)
	}
	before := f.counts()
	sold := f.c.UserPackage.GetX(f.ctx, pkgID)
	for _, target := range []*pb.PackagePlan{add, primary} {
		preview, err := repo.Preview(f.ctx, m511Customer, PackageChangeRequest{UserPackageID: pkgID, TargetPlanID: target.Id})
		require.Error(t, err)
		require.Nil(t, preview)
		f.dns.repo.BuildProvider = available
		confirmed := m511Preview(t, f, repo, m511Customer, pkgID, target.Id, false)
		f.dns.repo.BuildProvider = unavailable
		failed, err := m511Apply(f, repo, m511Customer, m511Confirm(confirmed))
		require.Error(t, err)
		require.Nil(t, failed)
	}
	require.Equal(t, before, f.counts())
	require.Equal(t, sold.Revision, f.c.UserPackage.GetX(f.ctx, pkgID).Revision)
	f.balance(t, m506Customer, "100")
}

// R-PKG-19 and U-077: late minutes still debit the original quota and
// entitlement before the change, while later minutes use the new quota.
func TestM511PostgresPackageChangeLateUsage(t *testing.T) {
	start := time.Date(time.Now().UTC().Year()+1, time.April, 1, 0, 0, 0, 0, time.UTC)
	f := newM507BillingFixture(t, start)
	pack := f.buyTraffic(t, 100, 1)
	target := m511Plan(t, f.m506Fixture, "TEST ONLY M511 late usage quota", "0", f.group.Id, &f.backup.Id, 200)
	f.dns.now = start.Add(10 * time.Minute)
	repo := NewPackageChangeRepo(f.purchase, nil, nil)
	preview := m511Preview(t, f.m506Fixture, repo, m511Customer, f.packageID, target.Id, false)
	_, err := m511Apply(f.m506Fixture, repo, m511Customer, m511Confirm(preview))
	require.NoError(t, err)

	const siteID = 511002
	oldMinute, newMinute := start.Add(5*time.Minute), start.Add(11*time.Minute)
	f.dns.now = start.Add(13 * time.Minute)
	f.writeUsage(t, f.packageID, siteID, newMinute, 80)
	f.sweepUsage(t)
	f.writeUsage(t, f.packageID, siteID, oldMinute, 130)
	f.sweepUsage(t)
	f.requireAccounted(t, oldMinute, m507MinuteAmounts{body: 130, poolDebit: 100, monthRaw: 130, monthUsed: 130, monthPool: 100},
		biz.TrafficPackDebit{PackID: pack.ID, Bytes: 30})
	f.requireAccounted(t, newMinute, m507MinuteAmounts{body: 80, poolDebit: 80, monthRaw: 210, monthUsed: 210, monthPool: 180})
	f.requireUsage(t, 210)
	require.EqualValues(t, 70, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes)

	f.writeUsage(t, f.packageID, siteID, oldMinute, 150)
	f.sweepUsage(t)
	f.requireAccounted(t, oldMinute, m507MinuteAmounts{body: 150, poolDebit: 100, monthRaw: 150, monthUsed: 150, monthPool: 100},
		biz.TrafficPackDebit{PackID: pack.ID, Bytes: 50})
	f.requireAccounted(t, newMinute, m507MinuteAmounts{body: 80, poolDebit: 80, monthRaw: 230, monthUsed: 230, monthPool: 180})
	f.requireUsage(t, 230)
	require.EqualValues(t, 50, f.c.UserTrafficPack.GetX(f.ctx, pack.ID).RemainingBytes)
}
