//go:build integration

package data

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/balancetxn"
	"cdn-go/app/admin/service/internal/data/ent/couponusage"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/crypto"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/money"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	m506Customer uint32 = 2101
	m506Other    uint32 = 2102
)

type m506Fixture struct {
	*m502Fixture
	db       *sql.DB
	ctx      context.Context
	admin    uint32
	finance  *FinanceRepo
	purchase *PackagePurchaseRepo
}

func newM506(t *testing.T) *m506Fixture {
	t.Helper()
	f := newM502(t)
	// DNS jobs use actual context deadlines, so place the month-end fixture
	// after the host clock while retaining an exact expected February end.
	year := time.Now().UTC().Year() + 1
	f.dns.now = time.Date(year, time.January, 31, 10, 45, 0, 0, time.UTC)
	ctx := f.dns.ctx
	// Use the same migrated PostgreSQL database without the DNS fixture's
	// single-threaded commit callback in the concurrent finance transactions.
	db := f.boundary.Driver.(*entsql.Driver).DB()
	financeClient := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	finance, err := NewFinanceRepo(financeClient, nil)
	require.NoError(t, err)
	finance.now = f.dns.repo.Nodes.Now
	for _, id := range []uint32{m506Customer, m506Other} {
		require.NoError(t, f.c.User.Create().SetID(id).SetTenantID(0).SetStatus(user.StatusNormal).
			SetUsername(fmt.Sprintf("test_m506_customer_%d", id)).SetUserType(appjwt.UserTypeCustomer).Exec(ctx))
	}
	admin, err := f.c.User.Create().SetTenantID(0).SetStatus(user.StatusNormal).
		SetUsername("test_m506_admin").SetUserType(appjwt.UserTypeAdmin).Save(ctx)
	require.NoError(t, err)
	keys, err := crypto.NewKeyring("m506-test-only", map[string][]byte{"m506-test-only": bytes.Repeat([]byte{0x56}, 32)})
	require.NoError(t, err)
	nodes := f.dns.repo.Nodes
	purchase := NewPackagePurchaseRepo(nodes, f.repo, finance, NewMarketingRepo(nodes), NewPackageEntitlementsRepo(nodes), keys)
	fixture := &m506Fixture{m502Fixture: f, db: db, ctx: ctx, admin: admin.ID, finance: finance, purchase: purchase}
	fixture.setPrice(t, "10")
	return fixture
}

func (f *m506Fixture) setPrice(t *testing.T, value string) {
	t.Helper()
	if value == "" {
		require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).ClearPriceMonth().Exec(f.ctx))
		return
	}
	amount, err := money.Parse(value)
	require.NoError(t, err)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetPriceMonth(amount).Exec(f.ctx))
}

func (f *m506Fixture) credit(t *testing.T, owner uint32, amount string) {
	t.Helper()
	_, err := f.finance.AdjustBalance(f.ctx, f.admin, &pb.AdjustBalanceRequest{
		UserId: uint64(owner), Amount: amount, Reason: "TEST-ONLY package purchase balance",
	})
	require.NoError(t, err)
}

func (f *m506Fixture) balance(t *testing.T, owner uint32, expected string) {
	t.Helper()
	balance, err := f.finance.GetBalance(f.ctx, uint64(owner))
	require.NoError(t, err)
	require.Equal(t, expected, balance.Amount)
}

func (f *m506Fixture) selection() *pb.PackagePurchaseSelection {
	return &pb.PackagePurchaseSelection{Category: pb.MarketingCategory_MARKETING_CATEGORY_NEW,
		PlanId: f.plan.Id, Period: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH}
}

func (f *m506Fixture) quote(t *testing.T, owner uint32, selection *pb.PackagePurchaseSelection) *pb.PackagePurchaseQuote {
	t.Helper()
	quote, err := f.purchase.Quote(f.ctx, owner, selection)
	require.NoError(t, err)
	require.NotEmpty(t, quote.Confirmation)
	return quote
}

func (f *m506Fixture) buy(t *testing.T, owner uint32, selection *pb.PackagePurchaseSelection) *pb.PackagePurchaseResult {
	t.Helper()
	quote := f.quote(t, owner, selection)
	result, err := f.purchase.Checkout(f.ctx, owner, &pb.ConfirmPackagePurchaseRequest{Selection: selection, Confirmation: quote.Confirmation})
	require.NoError(t, err)
	return result
}

func (f *m506Fixture) checkout(owner uint32, key string, req *pb.ConfirmPackagePurchaseRequest) (*pb.PackagePurchaseResult, error) {
	return m505Idempotent(f.ctx, key, func(ctx context.Context) (*pb.PackagePurchaseResult, error) {
		return f.purchase.Checkout(ctx, owner, req)
	})
}

func (f *m506Fixture) snapshot(t *testing.T, id uint64) packagePurchaseSnapshot {
	t.Helper()
	row, err := f.c.Order.Get(f.ctx, id)
	require.NoError(t, err)
	var snapshot packagePurchaseSnapshot
	require.NoError(t, json.Unmarshal(row.SnapshotJSON, &snapshot))
	return snapshot
}

type m506Counts struct {
	orders, ledger, packages, terms, upgrades, traffic, coupons, packageDNS, config, audit, receipts int
}

func (f *m506Fixture) counts() m506Counts {
	return m506Counts{
		orders: f.c.Order.Query().CountX(f.ctx), ledger: f.c.BalanceTxn.Query().CountX(f.ctx),
		packages: f.c.UserPackage.Query().CountX(f.ctx), terms: f.c.UserPackageTerm.Query().CountX(f.ctx),
		upgrades: f.c.UserUpgradePack.Query().CountX(f.ctx), traffic: f.c.UserTrafficPack.Query().CountX(f.ctx),
		coupons: f.c.CouponUsage.Query().CountX(f.ctx), packageDNS: f.c.Outbox.Query().Where(outbox.TypeEQ(biz.PackageDNSJob)).CountX(f.ctx),
		config: f.c.ChangeOutbox.Query().CountX(f.ctx), audit: f.c.OperationAuditLog.Query().CountX(f.ctx),
		receipts: f.c.IdempotencyRecord.Query().CountX(f.ctx),
	}
}

// R-PKG-01/02/03/15, R-FIN-04/08, U-074/075: a paid order and its DNS intent
// commit together. Price and authorization changes have distinct replay behavior.
func TestM506PostgresCheckoutSettlementAndDNS(t *testing.T) {
	f := newM506(t)
	f.credit(t, m506Customer, "24.000001")
	m501NoDNS(t, f.m403Fixture, f.c)
	_, err := f.purchase.marketing.CreateMarketingRule(f.ctx, &pb.CreateMarketingRuleRequest{
		Data: m504RuleInput("TEST-ONLY monthly promotion", "80", f.dns.now),
	})
	require.NoError(t, err)
	code := m504CouponInput("TEST-M506-SAVE", f.dns.now)
	code.DiscountType, code.DiscountValue, code.MinAmount = pb.MarketingDiscountType_MARKETING_DISCOUNT_TYPE_AMOUNT, "3", "8"
	code.PerUserLimit = 1
	coupon, err := f.purchase.marketing.CreateCoupon(f.ctx, &pb.CreateCouponRequest{Data: code})
	require.NoError(t, err)
	selection := f.selection()
	selection.CouponCode = trans.Ptr(" test-m506-save ")
	before := f.counts()
	quote := f.quote(t, m506Customer, selection)
	require.Equal(t, "10.000000", quote.OriginalAmount)
	require.Equal(t, "8.000000", quote.AfterMarketingAmount)
	require.Equal(t, "2.000000", quote.MarketingDiscountAmount)
	require.Equal(t, "3.000000", quote.CouponDiscountAmount)
	require.Equal(t, "5.000000", quote.DiscountAmount)
	require.Equal(t, "5.000000", quote.PayableAmount)
	require.Equal(t, "USDT", quote.Currency)
	require.Equal(t, before, f.counts())
	req := &pb.ConfirmPackagePurchaseRequest{Selection: selection, Confirmation: quote.Confirmation, Name: " TEST-ONLY purchased "}
	_, err = f.checkout(m506Other, "TEST-M506-purchase", req)
	require.True(t, pb.IsPackagePurchaseErrorReasonInvalidConfirmation(err), "%v", err)
	require.Equal(t, before, f.counts())

	result, err := f.checkout(m506Customer, "TEST-M506-purchase", req)
	require.NoError(t, err)
	require.Equal(t, pb.OrderType_ORDER_TYPE_PACKAGE_NEW, result.Order.Type)
	require.Equal(t, pb.OrderStatus_ORDER_STATUS_PAID, result.Order.Status)
	require.Equal(t, pb.OrderPaymentMethod_ORDER_PAYMENT_METHOD_BALANCE, result.Order.PaymentMethod)
	require.Equal(t, "5", result.Order.PayableAmount)
	require.Equal(t, "TEST-ONLY purchased", result.Package.Name)
	require.Equal(t, pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_PENDING, result.Package.DnsStatus)
	require.Equal(t, pb.UserPackageTermSource_USER_PACKAGE_TERM_SOURCE_NEW, result.Term.Source)
	require.Equal(t, result.Package.Id, result.Term.UserPackageId)
	require.Equal(t, result.Order.Id, result.Term.OrderId)
	require.Equal(t, "5", result.Term.Amount)
	require.Nil(t, result.Term.ClosedAt)
	require.Equal(t, f.dns.now, result.Term.StartsAt.AsTime())
	require.Equal(t, time.Date(f.dns.now.Year(), time.March, 0, 10, 45, 0, 0, time.UTC), result.Term.EndsAt.AsTime())
	require.Equal(t, result.Term.EndsAt.AsTime(), result.Package.ExpiresAt.AsTime())
	term := f.c.UserPackageTerm.GetX(f.ctx, result.Term.Id)
	err = f.c.UserPackageTerm.Create().SetUserPackageID(term.UserPackageID).SetOrderID(term.OrderID).
		SetSource(term.Source).SetStartsAt(term.StartsAt).SetEndsAt(term.EndsAt).SetAmount(term.Amount).Exec(f.ctx)
	require.True(t, ent.IsConstraintError(err), "one order can open only one billing term: %v", err)
	f.balance(t, m506Customer, "19.000001")
	entry := f.c.BalanceTxn.Query().Where(balancetxn.OrderIDEQ(result.Order.Id)).OnlyX(f.ctx)
	require.Equal(t, balancetxn.TypePURCHASE, entry.Type)
	require.Equal(t, "-5", entry.Amount.String())
	require.EqualValues(t, m506Customer, entry.OperatorID)
	use := f.c.CouponUsage.Query().Where(couponusage.OrderIDEQ(result.Order.Id)).OnlyX(f.ctx)
	require.Equal(t, coupon.Id, use.CouponID)
	audit := f.c.OperationAuditLog.Query().Where(operationauditlog.ResourceTypeEQ("cdn_order")).OnlyX(f.ctx)
	require.NotNil(t, audit.AfterData)
	require.NotNil(t, audit.UserID)
	var event financeAudit
	require.NoError(t, json.Unmarshal([]byte(*audit.AfterData), &event))
	require.Equal(t, "ORDER_SETTLE", event.Event)
	require.Equal(t, entry.ID, event.LedgerID)
	require.Equal(t, m506Customer, *audit.UserID)
	snapshot := f.snapshot(t, result.Order.Id)
	require.Equal(t, "PACKAGE_NEW", snapshot.Action)
	require.Equal(t, "MONTH", snapshot.Period)
	require.Equal(t, "Asia/Shanghai", snapshot.BillingZone)
	require.Equal(t, result.Package.Id, snapshot.UserPackageID)
	require.NotNil(t, snapshot.Price)
	require.Equal(t, coupon.Id, snapshot.Price.Coupon.ID)
	require.Equal(t, "8", snapshot.Price.AfterMarketingAmount.String())
	require.Equal(t, "5", snapshot.Price.PayableAmount.String())
	require.False(t, strings.Contains(string(f.c.Order.GetX(f.ctx, result.Order.Id).SnapshotJSON), quote.Confirmation))
	m501NoDNS(t, f.m403Fixture, f.c)
	require.Equal(t, before.packageDNS+1, f.counts().packageDNS)
	f.publish(t, f.c.UserPackage.GetX(f.ctx, result.Package.Id))
	ready, err := f.repo.GetOwned(f.ctx, m506Customer, result.Package.Id)
	require.NoError(t, err)
	require.Equal(t, pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_READY, ready.DnsStatus)

	f.dns.now = f.dns.now.Add(2 * time.Hour)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetEnabled(false).Exec(f.ctx))
	req.Selection.CouponCode, req.Name = trans.Ptr("TEST-M506-SAVE"), "TEST-ONLY purchased"
	committed := f.counts()
	replayed, err := f.checkout(m506Customer, "TEST-M506-purchase", req)
	require.NoError(t, err)
	require.True(t, proto.Equal(result, replayed))
	req.Name = "TEST-ONLY changed request"
	_, err = f.checkout(m506Customer, "TEST-M506-purchase", req)
	require.Equal(t, "IDEMPOTENCY_CONFLICT", kerrors.Reason(err))
	_, err = f.checkout(m506Customer, "TEST-M506-purchase-fresh", req)
	require.True(t, pb.IsPackageCatalogErrorReasonNotFound(err), "%v", err)
	require.NoError(t, f.c.User.UpdateOneID(m506Customer).SetStatus(user.StatusDisabled).Exec(f.ctx))
	req.Name = "TEST-ONLY purchased"
	_, err = f.checkout(m506Customer, "TEST-M506-purchase", req)
	require.Equal(t, 403, kerrors.Code(err))
	require.Equal(t, committed, f.counts())
}

// U-074, R-PKG-01/15, R-FIN-04/08: increases, decreases and same-payable
// detail changes all require new confirmation. A late PostgreSQL failure also
// rolls back the order, debit, coupon usage, fulfillment, DNS intent and receipt.
func TestM506PostgresPriceChangeAndCommitRollback(t *testing.T) {
	f := newM506(t)
	f.credit(t, m506Customer, "50")
	selection := f.selection()
	coupon := m504CouponInput("TEST-M506-ROLLBACK", f.dns.now)
	coupon.TotalLimit = 1
	_, err := f.purchase.marketing.CreateCoupon(f.ctx, &pb.CreateCouponRequest{Data: coupon})
	require.NoError(t, err)
	selection.CouponCode = &coupon.Code
	quote := f.quote(t, m506Customer, selection)
	req := &pb.ConfirmPackagePurchaseRequest{Selection: selection, Confirmation: quote.Confirmation}
	const key = "TEST-M506-rollback"
	before := f.counts()
	require.NoError(t, f.c.RootDomain.UpdateOneID(f.dns.root.Id).SetEnabled(false).Exec(f.ctx))
	_, err = f.checkout(m506Customer, key, req)
	require.True(t, pb.IsPackageCatalogErrorReasonInvalidRoot(err), "%v", err)
	require.NoError(t, f.c.RootDomain.UpdateOneID(f.dns.root.Id).SetEnabled(true).Exec(f.ctx))
	require.Equal(t, before, f.counts())
	assertConflict := func(original, payable string) {
		t.Helper()
		result, err := f.checkout(m506Customer, key, req)
		require.Nil(t, result)
		require.True(t, pb.IsPackagePurchaseErrorReasonPriceChanged(err), "%v", err)
		status := kerrors.FromError(err)
		require.EqualValues(t, 409, status.Code)
		fresh := &pb.PackagePurchaseQuote{}
		require.NoError(t, protojson.Unmarshal([]byte(status.Metadata["quote"]), fresh))
		require.Equal(t, original, fresh.OriginalAmount)
		require.Equal(t, payable, fresh.PayableAmount)
		require.NotEmpty(t, fresh.Confirmation)
		require.False(t, strings.Contains(fmt.Sprintf("%+v", err), fresh.Confirmation), "confirmation leaked through error formatting")
		req.Confirmation = fresh.Confirmation
		require.Equal(t, before, f.counts())
		f.balance(t, m506Customer, "50")
	}
	f.setPrice(t, "12")
	assertConflict("12.000000", "6.000000")
	f.setPrice(t, "8")
	assertConflict("8.000000", "4.000000")
	f.setPrice(t, "10")
	_, err = f.purchase.marketing.CreateMarketingRule(f.ctx, &pb.CreateMarketingRuleRequest{
		Data: m504RuleInput("TEST-ONLY same payable", "80", f.dns.now),
	})
	require.NoError(t, err)
	assertConflict("10.000000", "4.000000")

	// Expiry and a supplied blank use the coupon-specific error.
	validTime := f.dns.now
	f.dns.now = validTime.Add(time.Hour)
	_, err = f.checkout(m506Customer, key, req)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponUnavailable(err), "%v", err)
	f.dns.now = validTime
	selection.CouponCode = trans.Ptr("  ")
	_, err = f.purchase.Quote(f.ctx, m506Customer, selection)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponUnavailable(err), "%v", err)
	_, err = f.checkout(m506Customer, key, req)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponUnavailable(err), "%v", err)
	selection.CouponCode = &coupon.Code
	require.Equal(t, before, f.counts())

	// This deferred test-only trigger runs at commit, after the receipt is saved.
	_, err = f.db.ExecContext(f.ctx, `CREATE FUNCTION test_m506_reject_term() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'TEST-ONLY term rollback'; END; $$`)
	require.NoError(t, err)
	_, err = f.db.ExecContext(f.ctx, `CREATE CONSTRAINT TRIGGER test_m506_reject_term
AFTER INSERT ON cdn_user_package_term DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION test_m506_reject_term()`)
	require.NoError(t, err)
	result, err := f.checkout(m506Customer, key, req)
	require.Nil(t, result)
	require.ErrorContains(t, err, "TEST-ONLY term rollback")
	require.Equal(t, before, f.counts())
	f.balance(t, m506Customer, "50")
	m501NoDNS(t, f.m403Fixture, f.c)
	_, err = f.db.ExecContext(f.ctx, `DROP TRIGGER test_m506_reject_term ON cdn_user_package_term`)
	require.NoError(t, err)
	result, err = f.checkout(m506Customer, key, req)
	require.NoError(t, err)
	require.Equal(t, "4", result.Term.Amount)
	require.Equal(t, before.receipts+1, f.counts().receipts)
	require.Equal(t, before.coupons+1, f.counts().coupons)
	f.balance(t, m506Customer, "46")
}

// R-FIN-01/04, R-PKG-15 and U-074: concurrent confirmed quotes cannot
// overspend one ledger or consume the same last coupon use twice.
func TestM506PostgresConcurrentBalanceAndCoupon(t *testing.T) {
	f := newM506(t)
	f.credit(t, m506Customer, "10")
	selection := f.selection()
	left := &pb.ConfirmPackagePurchaseRequest{Selection: selection, Confirmation: f.quote(t, m506Customer, selection).Confirmation}
	right := proto.Clone(left).(*pb.ConfirmPackagePurchaseRequest)
	type outcome struct {
		owner  uint32
		result *pb.PackagePurchaseResult
		err    error
	}
	racePurchase := func(owners [2]uint32, requests [2]*pb.ConfirmPackagePurchaseRequest, prefix string) (outcome, outcome) {
		start, results := make(chan struct{}), make(chan outcome, len(owners))
		for i, owner := range owners {
			go func() {
				<-start
				result, err := f.checkout(owner, fmt.Sprintf("%s-%d", prefix, i), requests[i])
				results <- outcome{owner: owner, result: result, err: err}
			}()
		}
		close(start)
		winner, loser := <-results, <-results
		if winner.err != nil {
			winner, loser = loser, winner
		}
		return winner, loser
	}
	before := f.counts()
	winner, loser := racePurchase([2]uint32{m506Customer, m506Customer}, [2]*pb.ConfirmPackagePurchaseRequest{left, right}, "TEST-M506-balance")
	require.NoError(t, winner.err)
	require.NotNil(t, winner.result)
	require.Nil(t, loser.result)
	require.True(t, pb.IsFinanceErrorReasonInsufficientBalance(loser.err), "%v", loser.err)
	f.balance(t, m506Customer, "0")
	after := f.counts()
	require.Equal(t, before.orders+1, after.orders)
	require.Equal(t, before.ledger+1, after.ledger)
	require.Equal(t, before.packages+1, after.packages)
	require.Equal(t, before.terms+1, after.terms)
	require.Equal(t, before.packageDNS+1, after.packageDNS)
	require.Equal(t, before.receipts+1, after.receipts)

	f.credit(t, m506Customer, "5")
	f.credit(t, m506Other, "5")
	coupon := m504CouponInput("TEST-M506-LAST-USE", f.dns.now)
	coupon.TotalLimit, coupon.PerUserLimit = 1, 1
	_, err := f.purchase.marketing.CreateCoupon(f.ctx, &pb.CreateCouponRequest{Data: coupon})
	require.NoError(t, err)
	selection.CouponCode = &coupon.Code
	left = &pb.ConfirmPackagePurchaseRequest{Selection: selection, Confirmation: f.quote(t, m506Customer, selection).Confirmation}
	right = &pb.ConfirmPackagePurchaseRequest{Selection: selection, Confirmation: f.quote(t, m506Other, selection).Confirmation}
	before = f.counts()
	winner, loser = racePurchase([2]uint32{m506Customer, m506Other}, [2]*pb.ConfirmPackagePurchaseRequest{left, right}, "TEST-M506-coupon")
	require.NoError(t, winner.err)
	require.NotNil(t, winner.result)
	require.Nil(t, loser.result)
	require.True(t, pb.IsPackageMarketingErrorReasonCouponLimitReached(loser.err), "%v", loser.err)
	f.balance(t, winner.owner, "0")
	f.balance(t, loser.owner, "5")
	after = f.counts()
	require.Equal(t, before.orders+1, after.orders)
	require.Equal(t, before.ledger+1, after.ledger)
	require.Equal(t, before.packages+1, after.packages)
	require.Equal(t, before.terms+1, after.terms)
	require.Equal(t, before.coupons+1, after.coupons)
	require.Equal(t, before.packageDNS+1, after.packageDNS)
	require.Equal(t, before.receipts+1, after.receipts)
}

// R-PKG-03/04/05/06, U-068/U-075/U-076: renewals use the live sale
// eligibility and price while extending the same instance and its DNS identity.
func TestM506PostgresRenewalEligibilityAndTerms(t *testing.T) {
	f := newM506(t)
	f.credit(t, m506Customer, "50")
	initial := f.buy(t, m506Customer, f.selection())
	pkg := f.c.UserPackage.GetX(f.ctx, initial.Package.Id)
	f.publish(t, pkg)
	storedDNS := f.cname(t, pkg)
	used := int64(9007199254740993)
	require.NoError(t, f.c.UserPackage.UpdateOne(pkg).SetUsedBytes(used).
		SetDisableReasons([]string{"ADMIN", "ARREARS", "TRAFFIC_EXHAUSTED"}).SetStatus(userpackage.StatusDISABLED).Exec(f.ctx))
	f.setPrice(t, "12")
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetTrafficQuotaBytes(111).
		SetSaleScope(packageplan.SaleScopeASSIGNED).Exec(f.ctx))
	assign := func(grant bool) {
		t.Helper()
		plan := f.c.PackagePlan.GetX(f.ctx, f.plan.Id)
		_, err := f.catalog.SetAssignment(f.ctx, &pb.ChangePackagePlanAssignmentRequest{
			Id: plan.ID, Revision: plan.Revision, UserId: uint64(m506Customer),
		}, grant)
		require.NoError(t, err)
	}
	assign(true)
	require.NoError(t, f.c.PackageGroup.UpdateOneID(f.plan.GetGroupId()).SetVisible(false).Exec(f.ctx))
	_, err := f.purchase.Quote(f.ctx, m506Customer, f.selection())
	require.True(t, pb.IsPackageCatalogErrorReasonNotFound(err), "%v", err)
	renew := &pb.PackagePurchaseSelection{Category: pb.MarketingCategory_MARKETING_CATEGORY_RENEW,
		UserPackageId: pkg.ID, Period: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH}
	quote := f.quote(t, m506Customer, renew)
	require.Equal(t, "12.000000", quote.OriginalAmount)
	req := &pb.ConfirmPackagePurchaseRequest{Selection: renew, Confirmation: quote.Confirmation}
	_, err = f.purchase.Quote(f.ctx, m506Other, renew)
	require.Equal(t, "USER_PACKAGE_NOT_FOUND", kerrors.Reason(err))
	_, err = f.checkout(m506Other, "TEST-M506-foreign-renew", req)
	require.Equal(t, "USER_PACKAGE_NOT_FOUND", kerrors.Reason(err))
	before := f.counts()
	assign(false)
	_, err = f.checkout(m506Customer, "TEST-M506-renew", req)
	require.Equal(t, "USER_PACKAGE_NOT_AVAILABLE", kerrors.Reason(err))
	_, err = f.purchase.Quote(f.ctx, m506Customer, renew)
	require.Equal(t, "USER_PACKAGE_NOT_AVAILABLE", kerrors.Reason(err))
	assign(true)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetEnabled(false).Exec(f.ctx))
	_, err = f.checkout(m506Customer, "TEST-M506-renew", req)
	require.Equal(t, "USER_PACKAGE_NOT_AVAILABLE", kerrors.Reason(err))
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetEnabled(true).Exec(f.ctx))
	f.setPrice(t, "")
	_, err = f.checkout(m506Customer, "TEST-M506-renew", req)
	require.True(t, pb.IsPackagePurchaseErrorReasonPeriodUnavailable(err), "%v", err)
	_, err = f.purchase.Quote(f.ctx, m506Customer, renew)
	require.True(t, pb.IsPackagePurchaseErrorReasonPeriodUnavailable(err), "%v", err)
	require.Equal(t, before, f.counts())
	require.Equal(t, pkg.ExpiresAt, f.c.UserPackage.GetX(f.ctx, pkg.ID).ExpiresAt)
	f.balance(t, m506Customer, "40")

	f.setPrice(t, "12")
	renewed, err := f.checkout(m506Customer, "TEST-M506-renew", req)
	require.NoError(t, err)
	require.Equal(t, pb.OrderType_ORDER_TYPE_PACKAGE_RENEW, renewed.Order.Type)
	require.Equal(t, pb.UserPackageTermSource_USER_PACKAGE_TERM_SOURCE_RENEW, renewed.Term.Source)
	require.Equal(t, "12", renewed.Term.Amount)
	renewalStart := pkg.ExpiresAt.UTC()
	require.Equal(t, renewalStart, renewed.Term.StartsAt.AsTime())
	require.Equal(t, time.Date(renewalStart.Year(), time.March, renewalStart.Day(), 10, 45, 0, 0, time.UTC), renewed.Term.EndsAt.AsTime())
	require.Equal(t, used, renewed.Package.UsedBytes)
	require.Equal(t, initial.Package.CurrentMonthStart.AsTime(), renewed.Package.CurrentMonthStart.AsTime())
	require.True(t, proto.Equal(initial.Package.Snapshot, renewed.Package.Snapshot))
	require.Equal(t, before.packageDNS, f.counts().packageDNS)
	require.Equal(t, storedDNS.DesiredGeneration, f.cname(t, pkg).DesiredGeneration)
	assign(false)
	replayed, err := f.checkout(m506Customer, "TEST-M506-renew", req)
	require.NoError(t, err)
	require.True(t, proto.Equal(renewed, replayed))
	assign(true)

	f.dns.now = renewed.Term.EndsAt.AsTime().Add(2 * time.Hour)
	require.NoError(t, f.repo.SweepExpiry(f.ctx))
	current := f.c.UserPackage.GetX(f.ctx, pkg.ID)
	require.Contains(t, current.DisableReasons, "EXPIRED")
	late := f.buy(t, m506Customer, renew)
	require.Equal(t, f.dns.now, late.Term.StartsAt.AsTime())
	require.Equal(t, pkg.CnameFqdn, late.Package.CnameFqdn)
	require.Equal(t, used, late.Package.UsedBytes)
	restored := f.c.UserPackage.GetX(f.ctx, pkg.ID)
	require.ElementsMatch(t, []string{"ADMIN", "ARREARS", "TRAFFIC_EXHAUSTED"}, restored.DisableReasons)
	require.Equal(t, current.DNSEpoch+1, restored.DNSEpoch)
	require.True(t, f.c.Outbox.Query().Where(outbox.EventKeyEQ(packageDNSKey(pkg.ID, restored.DNSEpoch, packageDNSPublish))).ExistX(f.ctx))
	require.Equal(t, pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_PENDING, late.Package.DnsStatus)
	f.balance(t, m506Customer, "16")

	// Replays recheck the owned instance before returning its original receipt.
	require.NoError(t, f.c.UserPackage.UpdateOne(restored).SetStatus(userpackage.StatusDELETED).Exec(f.ctx))
	_, err = f.checkout(m506Customer, "TEST-M506-renew", req)
	require.Equal(t, "USER_PACKAGE_NOT_FOUND", kerrors.Reason(err))
}

// R-PKG-09/14/15, R-FIN-04, U-069: both pack products settle against
// the selected owned instance, and its renewal keeps each grant intact.
func TestM506PostgresPackPurchasesAndFreeTerm(t *testing.T) {
	f := newM506(t)
	f.credit(t, m506Customer, "30")
	initial := f.buy(t, m506Customer, f.selection())
	pkgID := initial.Package.Id
	f.dns.now = initial.Package.ExpiresAt.AsTime().Add(-time.Hour)
	upgrade, err := f.purchase.entitlements.CreateUpgradePack(f.ctx, &pb.CreateUpgradePackRequest{Data: &pb.UpgradePack{
		Name: "TEST-ONLY domains", Price: "2", Type: pb.UpgradePackType_UPGRADE_PACK_TYPE_DOMAIN, Quantity: 4,
		PlanIds: []uint64{f.plan.Id}, Enabled: trans.Ptr(true),
	}})
	require.NoError(t, err)
	traffic := m503Traffic(t, f.purchase.entitlements, f.ctx, "TEST-ONLY traffic", 2048, 2, f.plan.Id)
	upgradeSelection := &pb.PackagePurchaseSelection{
		Category: pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK, UserPackageId: pkgID, PackId: upgrade.Id,
	}
	trafficSelection := &pb.PackagePurchaseSelection{
		Category: pb.MarketingCategory_MARKETING_CATEGORY_TRAFFIC_PACK, UserPackageId: pkgID, PackId: traffic.Id,
	}
	_, err = f.purchase.Quote(f.ctx, m506Other, upgradeSelection)
	require.Equal(t, "USER_PACKAGE_NOT_FOUND", kerrors.Reason(err))
	_, err = f.purchase.Quote(f.ctx, m506Other, trafficSelection)
	require.Equal(t, "USER_PACKAGE_NOT_FOUND", kerrors.Reason(err))
	before := f.counts()
	upgradeReq := &pb.ConfirmPackagePurchaseRequest{Selection: upgradeSelection, Confirmation: f.quote(t, m506Customer, upgradeSelection).Confirmation}
	up, err := f.checkout(m506Customer, "TEST-M506-upgrade", upgradeReq)
	require.NoError(t, err)
	pack := f.buy(t, m506Customer, trafficSelection)
	require.Equal(t, pb.OrderType_ORDER_TYPE_UPGRADE_PACK, up.Order.Type)
	require.Equal(t, pb.OrderType_ORDER_TYPE_TRAFFIC_PACK, pack.Order.Type)
	require.Equal(t, "2", up.Order.PayableAmount)
	require.Equal(t, "3.24", pack.Order.PayableAmount)
	require.Nil(t, up.Term)
	require.Nil(t, pack.Term)
	grant := f.c.UserUpgradePack.GetX(f.ctx, up.EntitlementId)
	trafficGrant := f.c.UserTrafficPack.GetX(f.ctx, pack.EntitlementId)
	require.Equal(t, pkgID, grant.UserPackageID)
	require.Equal(t, pkgID, trafficGrant.UserPackageID)
	require.Equal(t, up.Order.Id, grant.OrderID)
	require.Equal(t, pack.Order.Id, trafficGrant.OrderID)
	require.EqualValues(t, 4, grant.Quantity)
	require.EqualValues(t, 2048, trafficGrant.RemainingBytes)
	require.Equal(t, f.dns.now.Add(48*time.Hour), trafficGrant.ExpiresAt.UTC())
	require.Equal(t, upgrade.Id, f.snapshot(t, up.Order.Id).PackID)
	require.Equal(t, traffic.Id, f.snapshot(t, pack.Order.Id).PackID)
	require.Equal(t, before.terms, f.counts().terms)
	require.Equal(t, before.packageDNS, f.counts().packageDNS)
	f.balance(t, m506Customer, "14.76")
	require.NoError(t, f.c.UserTrafficPack.UpdateOne(trafficGrant).SetRemainingBytes(1234).Exec(f.ctx))

	f.dns.now = initial.Package.ExpiresAt.AsTime().Add(time.Hour)
	_, err = f.purchase.Quote(f.ctx, m506Customer, trafficSelection)
	require.True(t, pb.IsPackageEntitlementsErrorReasonNotApplicable(err), "%v", err)
	replayed, err := f.checkout(m506Customer, "TEST-M506-upgrade", upgradeReq)
	require.NoError(t, err)
	require.True(t, proto.Equal(up, replayed))
	require.Zero(t, m503Quota(t, f.purchase.entitlements, f.ctx, m506Customer, pkgID).Domains)
	renew := &pb.PackagePurchaseSelection{Category: pb.MarketingCategory_MARKETING_CATEGORY_RENEW, UserPackageId: pkgID,
		Period: pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH}
	f.buy(t, m506Customer, renew)
	require.EqualValues(t, 4, m503Quota(t, f.purchase.entitlements, f.ctx, m506Customer, pkgID).Domains)
	sameTraffic := f.c.UserTrafficPack.GetX(f.ctx, pack.EntitlementId)
	require.EqualValues(t, 1234, sameTraffic.RemainingBytes)
	require.Equal(t, trafficGrant.ExpiresAt, sameTraffic.ExpiresAt)

	before = f.counts()
	free := f.selection()
	free.Period = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_YEAR
	zero := f.buy(t, m506Other, free)
	require.Equal(t, pb.OrderStatus_ORDER_STATUS_PAID, zero.Order.Status)
	require.Equal(t, "0", zero.Order.PayableAmount)
	require.Equal(t, "0", zero.Term.Amount)
	require.Equal(t, before.ledger, f.counts().ledger)
	f.balance(t, m506Other, "0")
}

// R-FIN-05, R-PKG-05/06/15, U-075/U-076: an unpriced quarter can be
// granted by an admin, and manual days are fixed 24-hour intervals.
func TestM506PostgresAdminAssignmentAndManualExtension(t *testing.T) {
	f := newM506(t)
	f.dns.now = time.Date(2025, time.December, 8, 7, 30, 0, 0, time.UTC)
	site, err := f.c.CDNSetting.Create().SetSection("site").SetKey("default").
		SetValueJSON(map[string]any{"timeZone": "America/New_York"}).Save(f.ctx)
	require.NoError(t, err)
	selection := f.selection()
	selection.Period = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER
	_, err = f.purchase.Quote(f.ctx, m506Customer, selection)
	require.True(t, pb.IsPackagePurchaseErrorReasonPeriodUnavailable(err), "%v", err)
	assign := &pb.AdminAssignPackageRequest{UserId: uint64(m506Customer), PlanId: f.plan.Id, Period: selection.Period}
	_, err = f.purchase.Assign(f.ctx, m506Customer, assign)
	require.Equal(t, 403, kerrors.Code(err))
	before := f.counts()
	assignWithKey := func(ctx context.Context) (*pb.AdminPackagePurchaseResult, error) {
		return f.purchase.Assign(ctx, f.admin, assign)
	}
	assigned, err := m505Idempotent(f.ctx, "TEST-M506-admin-assign", assignWithKey)
	require.NoError(t, err)
	require.Equal(t, pb.OrderType_ORDER_TYPE_ADMIN_ASSIGN, assigned.Order.Type)
	require.Equal(t, pb.OrderPaymentMethod_ORDER_PAYMENT_METHOD_NONE, assigned.Order.PaymentMethod)
	require.Equal(t, "0", assigned.Order.PayableAmount)
	require.Equal(t, "0", assigned.Term.Amount)
	require.Equal(t, pb.UserPackageTermSource_USER_PACKAGE_TERM_SOURCE_ADMIN, assigned.Term.Source)
	require.Equal(t, f.dns.now, assigned.Term.StartsAt.AsTime())
	require.Equal(t, time.Date(2026, time.March, 8, 7, 30, 0, 0, time.UTC), assigned.Term.EndsAt.AsTime())
	require.Nil(t, assigned.Package.Package.Snapshot.PriceQuarter)
	require.Equal(t, assigned.Package.Package.Id, assigned.Term.UserPackageId)
	require.Equal(t, assigned.Order.Id, assigned.Term.OrderId)
	snapshot := f.snapshot(t, assigned.Order.Id)
	require.Equal(t, "ADMIN_ASSIGN", snapshot.Action)
	require.Equal(t, "QUARTER", snapshot.Period)
	require.Equal(t, f.admin, snapshot.OperatorID)
	require.Equal(t, assigned.Package.Package.Id, snapshot.UserPackageID)
	require.Equal(t, before.packageDNS+1, f.counts().packageDNS)

	selection = f.selection()
	q := f.quote(t, m506Customer, selection)
	require.NoError(t, f.c.CDNSetting.UpdateOne(site).SetValueJSON(map[string]any{"timeZone": "Local"}).Exec(f.ctx))
	_, err = f.purchase.Quote(f.ctx, m506Customer, selection)
	require.True(t, pb.IsPackagePurchaseErrorReasonBillingTimeZoneInvalid(err), "%v", err)
	_, err = f.purchase.Checkout(f.ctx, m506Customer, &pb.ConfirmPackagePurchaseRequest{Selection: selection, Confirmation: q.Confirmation})
	require.True(t, pb.IsPackagePurchaseErrorReasonBillingTimeZoneInvalid(err), "%v", err)
	_, err = f.purchase.Assign(f.ctx, f.admin, assign)
	require.True(t, pb.IsPackagePurchaseErrorReasonBillingTimeZoneInvalid(err), "%v", err)
	replayed, err := m505Idempotent(f.ctx, "TEST-M506-admin-assign", assignWithKey)
	require.NoError(t, err)
	require.True(t, proto.Equal(assigned, replayed))

	f.dns.now = time.Date(2026, time.October, 31, 16, 0, 0, 0, time.UTC)
	pkgID := assigned.Package.Package.Id
	require.NoError(t, f.c.UserPackage.UpdateOneID(pkgID).SetUsedBytes(99).SetDisableReasons([]string{"ADMIN", "ARREARS"}).Exec(f.ctx))
	require.NoError(t, f.repo.SweepExpiry(f.ctx))
	current := f.c.UserPackage.GetX(f.ctx, pkgID)
	manual := &pb.AdminExtendPackageRequest{Id: pkgID, Revision: current.Revision, Days: 1}
	_, err = f.purchase.Extend(f.ctx, f.admin, &pb.AdminExtendPackageRequest{Id: pkgID, Revision: current.Revision})
	require.True(t, pb.IsPackagePurchaseErrorReasonInvalidRequest(err), "%v", err)
	extendWithKey := func(ctx context.Context) (*pb.AdminPackagePurchaseResult, error) {
		return f.purchase.Extend(ctx, f.admin, manual)
	}
	extended, err := m505Idempotent(f.ctx, "TEST-M506-manual", extendWithKey)
	require.NoError(t, err)
	require.Equal(t, pb.OrderType_ORDER_TYPE_ADMIN_ASSIGN, extended.Order.Type)
	require.Equal(t, pb.OrderPaymentMethod_ORDER_PAYMENT_METHOD_NONE, extended.Order.PaymentMethod)
	require.Equal(t, "0", extended.Term.Amount)
	require.Equal(t, pb.UserPackageTermSource_USER_PACKAGE_TERM_SOURCE_ADMIN, extended.Term.Source)
	require.Equal(t, f.dns.now, extended.Term.StartsAt.AsTime())
	require.Equal(t, f.dns.now.Add(24*time.Hour), extended.Term.EndsAt.AsTime())
	require.Equal(t, pkgID, extended.Term.UserPackageId)
	require.Equal(t, assigned.Package.Package.CnameFqdn, extended.Package.Package.CnameFqdn)
	require.EqualValues(t, 99, extended.Package.Package.UsedBytes)
	require.ElementsMatch(t, []string{"ADMIN", "ARREARS"}, f.c.UserPackage.GetX(f.ctx, pkgID).DisableReasons)
	snapshot = f.snapshot(t, extended.Order.Id)
	require.Equal(t, "ADMIN_EXTEND", snapshot.Action)
	require.Empty(t, snapshot.Period)
	require.Equal(t, f.admin, snapshot.OperatorID)
	require.EqualValues(t, 1, snapshot.Days)
	require.Equal(t, pkgID, snapshot.UserPackageID)
	replayed, err = m505Idempotent(f.ctx, "TEST-M506-manual", extendWithKey)
	require.NoError(t, err)
	require.True(t, proto.Equal(extended, replayed))
	_, err = m505Idempotent(f.ctx, "TEST-M506-manual-stale", extendWithKey)
	require.Equal(t, "USER_PACKAGE_CONFLICT_REVISION", kerrors.Reason(err))
	after := f.counts()
	require.Equal(t, before.ledger, after.ledger)
	require.Equal(t, before.orders+2, after.orders)
	require.Equal(t, before.terms+2, after.terms)
	require.Equal(t, before.coupons, after.coupons)
	require.Equal(t, before.receipts+2, after.receipts)
}
