//go:build integration

package data

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/changeoutbox"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

func m510DeleteRequest(preview *biz.PackageDeletePreview) biz.PackageDeleteRequest {
	return biz.PackageDeleteRequest{ID: preview.ID, Revision: preview.Revision, Mode: preview.Mode, Confirmation: preview.Confirmation}
}

func m510RequireDeletionIntent(t *testing.T, f *m502Fixture, before, after *ent.UserPackage, now time.Time) {
	t.Helper()
	ctx := f.dns.ctx
	require.Equal(t, userpackage.StatusDELETED, after.Status)
	require.NotNil(t, after.DeletedAt)
	require.True(t, after.DeletedAt.Equal(now))
	require.Equal(t, before.Revision+1, after.Revision)
	require.Equal(t, before.DNSEpoch+1, after.DNSEpoch)
	require.Equal(t, before.CnameEpoch, after.CnameEpoch)
	require.Equal(t, before.CnameFqdn, after.CnameFqdn)
	job := f.c.Outbox.Query().Where(outbox.EventKeyEQ(packageDNSKey(before.ID, after.DNSEpoch, packageDNSCleanup))).OnlyX(ctx)
	require.Equal(t, biz.PackageDNSJob, job.Type)
	require.True(t, now.Equal(job.NextAttemptAt))
	require.Equal(t, outbox.StatusPENDING, job.Status)
	event := f.c.ChangeOutbox.Query().Where(changeoutbox.ResourceTypeEQ("user_package"),
		changeoutbox.ResourceIDEQ(strconv.FormatUint(before.ID, 10)), changeoutbox.ReasonEQ("PACKAGE_DELETED")).OnlyX(ctx)
	require.ElementsMatch(t, []uint64{f.nodes[0].ID, f.nodes[1].ID}, event.NodeIds)
	require.True(t, now.Equal(event.CreatedAt))
}

// R-PKG-13/U-086: package-only deletion keeps the original terms, orders,
// owned entitlements, and both reconciled and still-dirty billing evidence.
func TestM510PostgresPackageOnlyDeletionRetainsHistory(t *testing.T) {
	f := newM506(t)
	f.credit(t, m506Customer, "25")
	bought := f.buy(t, m506Customer, f.selection())
	pkg := f.c.UserPackage.GetX(f.ctx, bought.Term.UserPackageId)
	billing := &m507BillingFixture{m506Fixture: f, packageID: pkg.ID}
	traffic := billing.buyTraffic(t, 100, 7)
	product, err := f.purchase.entitlements.CreateUpgradePack(f.ctx, &pb.CreateUpgradePackRequest{Data: &pb.UpgradePack{
		Name: "TEST ONLY M510 domain grant", Type: pb.UpgradePackType_UPGRADE_PACK_TYPE_DOMAIN,
		Quantity: 2, Price: "2", Enabled: trans.Ptr(true), PlanIds: []uint64{f.plan.Id},
	}})
	require.NoError(t, err)
	upgrade := f.buy(t, m506Customer, &pb.PackagePurchaseSelection{Category: pb.MarketingCategory_MARKETING_CATEGORY_UPGRADE_PACK,
		UserPackageId: pkg.ID, PackId: product.Id})

	f.publish(t, pkg)
	f.dns.now = f.dns.now.Add(3 * time.Minute)
	accountedMinute := f.dns.now.Truncate(time.Minute).Add(-2 * time.Minute)
	billing.writeUsage(t, pkg.ID, 51001, accountedMinute, 11)
	billing.sweepUsage(t)
	billing.writeUsage(t, pkg.ID, 51001, accountedMinute.Add(time.Minute), 12)
	accounted := billing.ledger(pkg.ID, accountedMinute)
	dirty := f.c.PackageUsageDirty.GetX(f.ctx, pkg.ID)
	pkg = f.c.UserPackage.GetX(f.ctx, pkg.ID)
	require.Positive(t, pkg.CnameEpoch)
	require.True(t, pkg.ExpiresAt.After(f.dns.now))
	term := f.c.UserPackageTerm.GetX(f.ctx, bought.Term.Id)
	order := f.c.Order.GetX(f.ctx, bought.Order.Id)
	balance, err := f.finance.GetBalance(f.ctx, uint64(m506Customer))
	require.NoError(t, err)
	before := f.counts()
	lines := f.c.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyHasPrefix(packageLinePrefix(pkg))).AllX(f.ctx)
	require.NotEmpty(t, lines)
	cname := f.cname(t, pkg)

	// PostgreSQL rounds sub-microsecond input. The cutoff must stay on the
	// deletion side of this UTC minute boundary. / U-086。
	f.dns.now = f.dns.now.Truncate(time.Minute).Add(time.Minute - 500*time.Nanosecond).
		In(time.FixedZone("TEST_ONLY_M510_OFFSET", 8*60*60))
	now := f.dns.now.UTC().Truncate(time.Microsecond)
	repo := NewPackageDeleteRepo(f.repo, nil)
	result, err := repo.Delete(f.ctx, biz.PackageDeleteRequest{ID: pkg.ID, Revision: pkg.Revision, Mode: biz.PackageDeleteOnly}, f.admin)
	require.NoError(t, err, "the backend can prove zero references without a package-only token")
	require.Equal(t, pkg.ID, result.Package.Id)
	require.Equal(t, pkg.Revision+1, result.Revision)
	require.Equal(t, pb.UserPackageStatus_USER_PACKAGE_STATUS_DELETED, result.Package.Status)
	deleted := f.c.UserPackage.GetX(f.ctx, pkg.ID)
	m510RequireDeletionIntent(t, f.m502Fixture, pkg, deleted, now)
	require.True(t, deleted.DeletedAt.Before(now.Truncate(time.Minute).Add(time.Minute)))
	require.Equal(t, pkg.ExpiresAt, deleted.ExpiresAt)
	_, err = f.repo.GetOwned(f.ctx, m506Customer, pkg.ID)
	require.ErrorContains(t, err, "USER_PACKAGE_NOT_FOUND")

	after := f.counts()
	require.Equal(t, before.orders, after.orders)
	require.Equal(t, before.ledger, after.ledger)
	require.Equal(t, before.terms, after.terms)
	require.Equal(t, before.upgrades, after.upgrades)
	require.Equal(t, before.traffic, after.traffic)
	require.Equal(t, before.packageDNS+1, after.packageDNS)
	require.Equal(t, before.config+1, after.config)
	f.balance(t, m506Customer, balance.Amount)
	require.Equal(t, order.Status, f.c.Order.GetX(f.ctx, order.ID).Status)
	require.Equal(t, term.EndsAt, f.c.UserPackageTerm.GetX(f.ctx, term.ID).EndsAt)
	require.Equal(t, traffic.RemainingBytes, f.c.UserTrafficPack.GetX(f.ctx, traffic.ID).RemainingBytes)
	require.Equal(t, pkg.ID, f.c.UserUpgradePack.GetX(f.ctx, upgrade.EntitlementId).UserPackageID)
	require.Equal(t, accounted.ID, billing.ledger(pkg.ID, accountedMinute).ID)
	require.Equal(t, accounted.BodyBytes, billing.ledger(pkg.ID, accountedMinute).BodyBytes)
	require.Equal(t, dirty.Minute, f.c.PackageUsageDirty.GetX(f.ctx, pkg.ID).Minute)

	cnameAfter := f.cname(t, pkg)
	require.Equal(t, cname.ProviderRecordID, cnameAfter.ProviderRecordID)
	require.Equal(t, cname.DesiredGeneration, cnameAfter.DesiredGeneration)
	for _, previous := range lines {
		current := f.c.DNSRecordState.GetX(f.ctx, previous.ID)
		require.Equal(t, previous.ProviderRecordID, current.ProviderRecordID)
		require.Equal(t, previous.DesiredGeneration, current.DesiredGeneration)
	}
}

type m510CommitResources struct {
	m510PreviewResources
	target, failOn uint64
	now            func() time.Time
	calls          []uint64
}

func (r *m510CommitResources) DeleteTx(ctx context.Context, tx *ent.Tx, ref biz.PackageDeleteReference, _ uint32) error {
	r.calls = append(r.calls, ref.ID)
	if ref.ID == r.failOn {
		return errors.New("TEST_ONLY_M510_RESOURCE_DELETE_FAILED")
	}
	removed, err := tx.Client().ExecContext(ctx, `
		DELETE FROM cdn_site_m510_fixture
		WHERE kind=$1 AND id=$2 AND user_id=$3 AND user_package_id=$4 AND revision=$5`,
		ref.Kind, ref.ID, ref.UserID, ref.PackageID, ref.Revision)
	if err != nil {
		return err
	}
	count, err := removed.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return biz.PackageDeleteError(biz.PackageDeleteReasonPreviewChanged)
	}
	return RecordConfigChangeTx(ctx, tx, strings.ToLower(ref.Kind), ref.ID, "TEST_ONLY_M510_RESOURCE_DELETED", []uint64{r.target}, r.now())
}

type m510FailCleanupSeal struct {
	biz.SecretStore
	purpose string
}

func (s m510FailCleanupSeal) Seal(purpose string, plaintext []byte) (string, error) {
	if purpose == s.purpose {
		return "", errors.New("TEST_ONLY_M510_CLEANUP_SEAL_FAILED")
	}
	return s.SecretStore.Seal(purpose, plaintext)
}

// R-PKG-13: each binding/revision is rechecked under the inventory fence, and
// failed domain deletes or cleanup intents roll back every local effect.
func TestM510PostgresCascadeRechecksAndRollsBack(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	pkg, other := f.open(t, 2101, time.Hour), f.open(t, 2102, time.Hour)
	const actor = uint32(1)
	exec := func(query string, args ...any) {
		t.Helper()
		require.NoError(t, f.dns.repo.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			_, err := tx.Client().ExecContext(ctx, query, args...)
			return err
		}))
	}
	exec(`CREATE TABLE cdn_site_m510_fixture (
		kind TEXT NOT NULL, id BIGINT NOT NULL PRIMARY KEY, user_id BIGINT NOT NULL,
		user_package_id BIGINT NOT NULL, revision BIGINT NOT NULL, name TEXT NOT NULL
	)`)
	resources := &m510CommitResources{m510PreviewResources: m510PreviewResources{t},
		target: f.nodes[0].ID, now: f.dns.repo.Nodes.Now}
	repo := NewPackageDeleteRepo(f.repo, resources)
	preview := func(mode biz.PackageDeleteMode) *biz.PackageDeletePreview {
		t.Helper()
		value, err := repo.Preview(ctx, pkg.ID, mode, actor)
		require.NoError(t, err)
		return value
	}
	reject := func(req biz.PackageDeleteRequest, actor uint32, reason string) {
		t.Helper()
		result, err := repo.Delete(ctx, req, actor)
		require.Nil(t, result)
		require.ErrorContains(t, err, reason)
	}
	add := func(id uint64, p *ent.UserPackage, kind string) {
		t.Helper()
		exec(`INSERT INTO cdn_site_m510_fixture (kind,id,user_id,user_package_id,revision,name)
			VALUES ($1,$2,$3,$4,1,$5)`, kind, id, p.UserID, p.ID, "TEST ONLY M510 bound resource")
	}

	empty := m510DeleteRequest(preview(biz.PackageDeleteOnly))
	add(21, pkg, biz.PackageDeleteSite)
	add(29, other, biz.PackageDeleteSite)
	reject(empty, actor, biz.PackageDeleteReasonReferences)
	empty.Confirmation = ""
	reject(empty, actor, biz.PackageDeleteReasonReferences)

	old := m510DeleteRequest(preview(biz.PackageDeleteCascade))
	add(22, pkg, biz.PackageDeleteStream)
	reject(old, actor, biz.PackageDeleteReasonPreviewChanged)
	old = m510DeleteRequest(preview(biz.PackageDeleteCascade))
	exec(`UPDATE cdn_site_m510_fixture SET revision = revision + 1 WHERE id = 21`)
	reject(old, actor, biz.PackageDeleteReasonPreviewChanged)

	old = m510DeleteRequest(preview(biz.PackageDeleteCascade))
	_, err := f.repo.SetAdminDisabled(ctx, &pb.ChangeUserPackageStatusRequest{
		Id: pkg.ID, Revision: pkg.Revision, Note: "TEST ONLY M510 existing audit",
	}, true, actor)
	require.NoError(t, err)
	pkg = f.c.UserPackage.GetX(ctx, pkg.ID)
	reject(old, actor, biz.PackageDeleteReasonPreviewChanged)
	old.Revision = pkg.Revision
	reject(old, actor, biz.PackageDeleteReasonPreviewChanged)
	req := m510DeleteRequest(preview(biz.PackageDeleteCascade))
	reject(req, actor+1, biz.PackageDeleteReasonConfirmationInvalid)
	missing := req
	missing.Confirmation = ""
	reject(missing, actor, biz.PackageDeleteReasonConfirmationRequired)

	exec(`CREATE TABLE cdn_stream_m510_unverified (id BIGINT NOT NULL)`)
	exec(`INSERT INTO cdn_stream_m510_unverified (id) VALUES (1)`)
	reject(req, actor, biz.PackageDeleteReasonReferenceUnavailable)
	exec(`DELETE FROM cdn_stream_m510_unverified WHERE id = 1`)
	require.Empty(t, resources.calls)

	outboxCount := f.c.Outbox.Query().CountX(ctx)
	configCount := f.c.ChangeOutbox.Query().CountX(ctx)
	assertRolledBack := func() {
		t.Helper()
		current := f.c.UserPackage.GetX(ctx, pkg.ID)
		require.Equal(t, pkg.Status, current.Status)
		require.Nil(t, current.DeletedAt)
		require.Equal(t, pkg.Revision, current.Revision)
		require.Equal(t, pkg.DNSEpoch, current.DNSEpoch)
		require.JSONEq(t, string(pkg.AdminActionsJSON), string(current.AdminActionsJSON))
		require.Len(t, preview(biz.PackageDeleteCascade).Resources, 2)
		require.Equal(t, outboxCount, f.c.Outbox.Query().CountX(ctx))
		require.Equal(t, configCount, f.c.ChangeOutbox.Query().CountX(ctx))
	}
	resources.failOn = 21 // The fixture enumerates 22 first, which already writes a config intent.
	reject(req, actor, "TEST_ONLY_M510_RESOURCE_DELETE_FAILED")
	require.Equal(t, []uint64{22, 21}, resources.calls)
	assertRolledBack()
	resources.failOn = 0

	secrets := f.dns.repo.Secrets
	f.dns.repo.Secrets = m510FailCleanupSeal{secrets, biz.NotificationAAD(packageDNSKey(pkg.ID, pkg.DNSEpoch+1, packageDNSCleanup))}
	reject(req, actor, "TEST_ONLY_M510_CLEANUP_SEAL_FAILED")
	f.dns.repo.Secrets = secrets
	assertRolledBack()

	result, err := repo.Delete(ctx, req, actor)
	require.NoError(t, err)
	require.Equal(t, pb.UserPackageStatus_USER_PACKAGE_STATUS_DELETED, result.Package.Status)
	deleted := f.c.UserPackage.GetX(ctx, pkg.ID)
	m510RequireDeletionIntent(t, f, pkg, deleted, f.dns.now.UTC().Truncate(time.Microsecond))
	require.Equal(t, outboxCount+1, f.c.Outbox.Query().CountX(ctx))
	require.Equal(t, configCount+3, f.c.ChangeOutbox.Query().CountX(ctx))
	remaining, err := resources.References(ctx, f.c, pkg.ID)
	require.NoError(t, err)
	require.Empty(t, remaining)
	otherRefs, err := resources.References(ctx, f.c, other.ID)
	require.NoError(t, err)
	require.Len(t, otherRefs, 1)
	require.EqualValues(t, 29, otherRefs[0].ID)
	require.Equal(t, other.Status, f.c.UserPackage.GetX(ctx, other.ID).Status)
	var actions []json.RawMessage
	require.NoError(t, json.Unmarshal(deleted.AdminActionsJSON, &actions))
	require.Len(t, actions, 2)
	var stop packageAdminAction
	require.NoError(t, json.Unmarshal(actions[0], &stop))
	require.Equal(t, "TEST ONLY M510 existing audit", stop.Note)
	var audit packageDeleteAudit
	require.NoError(t, json.Unmarshal(actions[1], &audit))
	require.Equal(t, "DELETE", audit.Action)
	require.Equal(t, actor, audit.ActorID)
	require.True(t, deleted.DeletedAt.Equal(audit.At))
	require.Equal(t, biz.PackageDeleteCascade, audit.Mode)
	require.Len(t, audit.Resources, 2)

	reject(req, actor, "USER_PACKAGE_NOT_FOUND")
	require.Equal(t, outboxCount+1, f.c.Outbox.Query().CountX(ctx))
}
