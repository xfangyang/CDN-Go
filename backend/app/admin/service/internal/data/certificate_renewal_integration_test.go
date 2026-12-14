//go:build integration

package data

import (
	"context"
	"fmt"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/certificate"
	"cdn-go/app/admin/service/internal/data/ent/certificatematerial"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/notificationtask"
	"cdn-go/pkg/acmeclient"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
)

// M6-06 / R-CERT-01, R-CERT-05, R-CERT-06: automatic renewal 30 days before
// expiry rolls the new material out as CANDIDATE, promotes it only once every
// node applied it, rolls back on a node failure, and a CERT_EXPIRY notice
// goes out once per expiry date 7 days ahead.
func TestM606PostgresCertificateRenewal(t *testing.T) {
	f := newM506(t)
	now := f.dns.repo.Nodes.Now()
	ca := newS6TestCA(t, now)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	certs := NewCertificateRepo(f.repo)
	certs.Roots = ca.pool
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	for _, n := range f.nodes {
		require.NoError(t, f.c.Node.UpdateOneID(n.ID).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Exec(f.ctx))
	}
	served, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "www.example.test"))
	require.NoError(t, err)
	require.NoError(t, f.dns.repo.System.Initialize(f.ctx))
	require.NoError(t, f.c.CDNSetting.Update().Where(cdnsetting.SectionEQ("acme"), cdnsetting.KeyEQ("default")).
		SetValueJSON(map[string]any{"email": "acme-test@example.test", "zerosslEabKid": ""}).Exec(f.ctx))

	acme := NewCertificateACME(certs, f.dns.repo.System, &m606Queue{c: f.c, present: map[uint64]acmeTokenPayload{}, removed: map[uint64]acmeTokenPayload{}})
	serial, ttl := int64(40), 20*24*time.Hour
	acme.Obtain = func(_ context.Context, req acmeclient.Request) (acmeclient.Result, error) {
		serial++
		certPEM, keyPEM := ca.issue(t, serial, now, ttl, req.Domains...)
		return acmeclient.Result{CertificatePEM: certPEM, PrivateKeyPEM: keyPEM,
			Account: acmeclient.Account{Email: req.Account.Email, KeyPEM: "TEST-ONLY-KEY", Registration: `{"uri":"https://ca.example.test/acct/3"}`}}, nil
	}
	applied := map[uint64]packageSwitchNodeEvidence{}
	acme.Evidence = func(_ context.Context, _ *ent.Client, targets map[uint64]uint64, _ time.Time) (map[uint64]packageSwitchNodeEvidence, error) {
		out := map[uint64]packageSwitchNodeEvidence{}
		for id := range targets {
			out[id] = applied[id]
		}
		return out, nil
	}
	run := func() {
		t.Helper()
		job, err := f.dns.repo.System.ClaimTask(f.ctx, f.dns.repo.Nodes.Now(), []string{biz.CertificateIssueTask})
		require.NoError(t, err)
		require.NotNil(t, job)
		require.NoError(t, acme.ExecuteIssue(f.ctx, job))
	}
	sweep := func() {
		t.Helper()
		acme.sweep.last = time.Time{}
		require.NoError(t, acme.Sweep(f.ctx))
	}
	material := func(id uint64, slot certificatematerial.Slot) int {
		return f.c.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(id), certificatematerial.SlotEQ(slot)).CountX(f.ctx)
	}

	// First issuance has nothing to roll out: it becomes ACTIVE at once.
	created, err := certs.Create(f.ctx, m506Customer, &pb.Certificate{Name: trans.Ptr("renew"), Type: pb.CertificateType_CERTIFICATE_TYPE_LETSENCRYPT,
		Domains: []string{"www.example.test"}, AutoRenew: true})
	require.NoError(t, err)
	run()
	first := f.c.Certificate.GetX(f.ctx, created.Id)
	require.Equal(t, certificate.StatusVALID, first.Status)
	require.Equal(t, 1, material(created.Id, certificatematerial.SlotACTIVE))
	require.NoError(t, f.c.Site.UpdateOneID(served.Id).SetCertificateID(created.Id).Exec(f.ctx))
	activePEM, _, err := certs.ServingMaterial(f.ctx, f.c, created.Id)
	require.NoError(t, err)

	// R-CERT-05: within 30 days the sweep queues a renewal; the result is a
	// CANDIDATE that snapshots serve while ACTIVE stays untouched.
	ttl = 90 * 24 * time.Hour
	sweep()
	require.Equal(t, certificate.StatusPENDING, f.c.Certificate.GetX(f.ctx, created.Id).Status)
	run()
	staged := f.c.Certificate.GetX(f.ctx, created.Id)
	require.NotNil(t, staged.CandidateSince)
	require.NotEmpty(t, staged.CandidateTargets)
	require.Equal(t, first.NotAfter.Unix(), staged.NotAfter.Unix(), "ACTIVE metadata until promotion")
	require.Equal(t, 1, material(created.Id, certificatematerial.SlotCANDIDATE))
	_, err = certs.Issue(f.ctx, m506Customer, created.Id, staged.Revision)
	require.Equal(t, "CERTIFICATE_ISSUING", s2Reason(t, err), "no manual reissue during the rollout")
	candidatePEM, _, err := certs.ServingMaterial(f.ctx, f.c, created.Id)
	require.NoError(t, err)
	require.NotEqual(t, activePEM, candidatePEM)

	// One node failed: roll back to ACTIVE and pause renewals for a day.
	targets := decodeCandidateTargets(staged.CandidateTargets)
	var failedID uint64
	for id := range targets {
		failedID = id
		break
	}
	applied[failedID] = packageSwitchNodeEvidence{Failed: true}
	sweep()
	rolled := f.c.Certificate.GetX(f.ctx, created.Id)
	require.Nil(t, rolled.CandidateSince)
	require.Contains(t, rolled.LastError, "CANDIDATE_ROLLED_BACK")
	require.NotNil(t, rolled.RenewRetryAt)
	require.Zero(t, material(created.Id, certificatematerial.SlotCANDIDATE))
	servingPEM, _, err := certs.ServingMaterial(f.ctx, f.c, created.Id)
	require.NoError(t, err)
	require.Equal(t, activePEM, servingPEM)
	sweep()
	require.Equal(t, certificate.StatusVALID, f.c.Certificate.GetX(f.ctx, created.Id).Status, "backoff holds the next renewal")

	// After the backoff the renewal runs again and every node applies it.
	require.NoError(t, f.c.Certificate.UpdateOneID(created.Id).SetRenewRetryAt(now.Add(-time.Minute)).Exec(f.ctx))
	sweep()
	run()
	for id := range decodeCandidateTargets(f.c.Certificate.GetX(f.ctx, created.Id).CandidateTargets) {
		applied[id] = packageSwitchNodeEvidence{Applied: true}
	}
	sweep()
	promoted := f.c.Certificate.GetX(f.ctx, created.Id)
	require.Nil(t, promoted.CandidateSince)
	require.Empty(t, promoted.LastError)
	require.True(t, promoted.NotAfter.After(*first.NotAfter))
	require.Equal(t, 1, material(created.Id, certificatematerial.SlotACTIVE))
	require.Equal(t, 1, material(created.Id, certificatematerial.SlotPREVIOUS))
	require.Zero(t, material(created.Id, certificatematerial.SlotCANDIDATE))
	got, err := certs.Get(f.ctx, m506Customer, created.Id)
	require.NoError(t, err)
	require.Equal(t, pb.CertificateStatus_CERTIFICATE_STATUS_VALID, got.Status)

	// R-CERT-06: 7 days ahead, one CERT_EXPIRY intent per expiry date; the
	// user's subscription still decides whether it is queued.
	soon := now.Add(5 * 24 * time.Hour)
	require.NoError(t, f.c.Certificate.UpdateOneID(created.Id).SetNotAfter(soon).SetAutoRenew(false).Exec(f.ctx))
	sweep()
	sweep()
	require.True(t, f.c.Certificate.GetX(f.ctx, created.Id).ExpiryNotifiedFor.Equal(soon))
	require.LessOrEqual(t, f.c.NotificationTask.Query().Where(notificationtask.MessageTypeEQ("CERT_EXPIRY")).CountX(f.ctx), 1)
}

// R-CERT-07: new certificates stop at the packages' cert_limit; 0 means
// unlimited.
func TestRCERT07PostgresCertificateLimit(t *testing.T) {
	f := newM506(t)
	certs := NewCertificateRepo(f.repo)
	require.NoError(t, f.dns.repo.System.Initialize(f.ctx))
	require.NoError(t, f.c.CDNSetting.Update().Where(cdnsetting.SectionEQ("acme"), cdnsetting.KeyEQ("default")).
		SetValueJSON(map[string]any{"email": "acme-test@example.test", "zerosslEabKid": ""}).Exec(f.ctx))
	pkg := f.open(t, m506Customer, 72*time.Hour)
	setLimit := func(limit uint32) {
		t.Helper()
		row := f.c.UserPackage.GetX(f.ctx, pkg.ID)
		snapshot, err := soldPackageBaseSnapshot(row)
		require.NoError(t, err)
		snapshot.CertLimit = limit
		raw, err := protojson.Marshal(snapshot)
		require.NoError(t, err)
		require.NoError(t, f.c.UserPackage.UpdateOneID(pkg.ID).SetPlanSnapshotJSON(raw).Exec(f.ctx))
	}
	create := func(name string) error {
		_, err := certs.Create(f.ctx, 0, &pb.Certificate{Name: trans.Ptr(name), UserId: trans.Ptr(uint64(m506Customer)),
			Type: pb.CertificateType_CERTIFICATE_TYPE_LETSENCRYPT, Domains: []string{"*.limit.example.test"},
			DnsApiRef: trans.Ptr(fmt.Sprintf("dns_account:%d", f.dns.account.Id))})
		return err
	}
	setLimit(1)
	require.NoError(t, create("first"))
	require.Equal(t, "CERTIFICATE_LIMIT_EXCEEDED", s2Reason(t, create("second")))
	setLimit(0)
	require.NoError(t, create("second"))
}
