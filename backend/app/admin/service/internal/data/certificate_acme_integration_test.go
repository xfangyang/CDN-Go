//go:build integration

package data

import (
	"context"
	"encoding/json"
	"errors"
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
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/pkg/acmeclient"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

// m606Queue records ACME token node tasks as outbox rows that nodes have
// already completed, so Present sees real statuses.
type m606Queue struct {
	c       *ent.Client
	fail    bool
	present map[uint64]acmeTokenPayload
	removed map[uint64]acmeTokenPayload
}

func (q *m606Queue) Queue(ctx context.Context, nodeID uint64, key, kind string, payload []byte, _ biz.TaskOptions) (uint64, error) {
	if kind != biz.ACMEHTTPTokenTask {
		return 0, errors.New("unexpected node task " + kind)
	}
	var p acmeTokenPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return 0, err
	}
	if existing, err := q.c.Outbox.Query().Where(outbox.EventKeyEQ(key)).Only(ctx); err == nil {
		return existing.ID, nil // NodeTaskRepo.Queue is idempotent by key.
	}
	status := outbox.StatusSUCCEEDED
	if q.fail {
		status = outbox.StatusFAILED
	}
	row, err := q.c.Outbox.Create().SetType(biz.NodeTaskOutboxType).SetEventKey(key).SetPayloadCiphertext("TEST-ONLY").
		SetStatus(status).SetNextAttemptAt(time.Now()).Save(ctx)
	if err != nil {
		return 0, err
	}
	if p.Remove {
		q.removed[nodeID] = p
	} else {
		q.present[nodeID] = p
	}
	return row.ID, nil
}

// M6-06 / §13, R-CERT-01, R-CERT-03: ACME issuance through the real
// repository, task lease and PostgreSQL; the CA itself is replaced.
func TestM606PostgresACMEIssue(t *testing.T) {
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
	served, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "www.example.test", "*.img.example.test"))
	require.NoError(t, err)
	acmeCert := func(domains ...string) *pb.Certificate {
		return &pb.Certificate{Name: trans.Ptr("acme"), Type: pb.CertificateType_CERTIFICATE_TYPE_LETSENCRYPT, Domains: domains, AutoRenew: true}
	}

	// §13: issuance needs the administrator's ACME contact first.
	_, err = certs.Create(f.ctx, m506Customer, acmeCert("www.example.test"))
	require.Equal(t, "CERTIFICATE_ACME_NOT_CONFIGURED", s2Reason(t, err))
	require.NoError(t, f.c.CDNSetting.Create().SetSection("acme").SetKey("default").
		SetValueJSON(map[string]any{"email": "acme-test@example.test", "zerosslEabKid": ""}).
		OnConflictColumns(cdnsetting.FieldSection, cdnsetting.FieldKey).
		Update(func(u *ent.CDNSettingUpsert) {
			u.SetValueJSON(map[string]any{"email": "acme-test@example.test", "zerosslEabKid": ""})
		}).Exec(f.ctx))
	_, err = certs.Create(f.ctx, m506Customer, &pb.Certificate{Name: trans.Ptr("z"), Type: pb.CertificateType_CERTIFICATE_TYPE_ZEROSSL, Domains: []string{"www.example.test"}})
	require.Equal(t, "CERTIFICATE_ACME_NOT_CONFIGURED", s2Reason(t, err), "ZeroSSL also needs EAB")

	// R-CERT-03: HTTP-01 needs names the caller's nodes serve; wildcards need DNS-01.
	_, err = certs.Create(f.ctx, m506Customer, acmeCert("*.img.example.test"))
	require.Equal(t, "CERTIFICATE_WILDCARD_NEEDS_DNS", s2Reason(t, err))
	_, err = certs.Create(f.ctx, m506Other, acmeCert("www.example.test"))
	require.Equal(t, "CERTIFICATE_DOMAIN_NOT_SERVED", s2Reason(t, err))
	_, err = certs.Create(f.ctx, m506Customer, acmeCert("other.example.test"))
	require.Equal(t, "CERTIFICATE_DOMAIN_NOT_SERVED", s2Reason(t, err))
	// Customers cannot borrow an operator DNS account. / decision 0008
	for _, ref := range []string{"dns:1", fmt.Sprintf("dns_account:%d", f.dns.account.Id), "user_dns_api:1"} {
		withDNS := acmeCert("www.example.test")
		withDNS.DnsApiRef = trans.Ptr(ref)
		_, err = certs.Create(f.ctx, m506Customer, withDNS)
		require.Equal(t, "CERTIFICATE_INVALID_DNS_API", s2Reason(t, err), ref)
	}

	created, err := certs.Create(f.ctx, m506Customer, acmeCert("www.example.test", "a.img.example.test"))
	require.NoError(t, err)
	require.Equal(t, pb.CertificateStatus_CERTIFICATE_STATUS_PENDING, created.Status)
	require.Equal(t, []string{"a.img.example.test", "www.example.test"}, created.Domains)
	require.Equal(t, 1, f.c.Outbox.Query().Where(outbox.TypeEQ(biz.CertificateIssueTask)).CountX(f.ctx))
	// A pending certificate cannot serve a site yet, and cannot be queued twice.
	require.Equal(t, "SITE_CERTIFICATE_NOT_READY", s2Reason(t,
		checkSiteCertificate(f.ctx, f.c, created.Id, uint64(m506Customer), []string{"www.example.test"})))
	_, err = certs.Issue(f.ctx, m506Customer, created.Id, created.Revision)
	require.Equal(t, "CERTIFICATE_ISSUING", s2Reason(t, err))

	queue := &m606Queue{c: f.c, present: map[uint64]acmeTokenPayload{}, removed: map[uint64]acmeTokenPayload{}}
	acme := NewCertificateACME(certs, f.dns.repo.System, queue)
	acme.PollInterval = 10 * time.Millisecond
	acme.TokenWait = 5 * time.Second
	token := "TEST_ONLY_token_0123456789abcdef"
	var seen acmeclient.Request
	acme.Obtain = func(ctx context.Context, req acmeclient.Request) (acmeclient.Result, error) {
		seen = req
		account := acmeclient.Account{Email: req.Account.Email, KeyPEM: "TEST-ONLY-KEY", Registration: `{"uri":"https://ca.example.test/acct/1"}`}
		if err := req.HTTP01.Present(ctx, "www.example.test", token, token+".TEST_ONLY_thumbprint"); err != nil {
			return acmeclient.Result{Account: account}, err
		}
		if err := req.HTTP01.CleanUp(ctx, "www.example.test", token, token+".TEST_ONLY_thumbprint"); err != nil {
			return acmeclient.Result{Account: account}, err
		}
		certPEM, keyPEM := ca.issue(t, 30, now, 90*24*time.Hour, req.Domains...)
		return acmeclient.Result{CertificatePEM: certPEM, PrivateKeyPEM: keyPEM, Account: account}, nil
	}
	claim := func() *biz.TaskJob {
		job, err := f.dns.repo.System.ClaimTask(f.ctx, f.dns.repo.Nodes.Now(), []string{biz.CertificateIssueTask})
		require.NoError(t, err)
		require.NotNil(t, job)
		return job
	}

	require.NoError(t, acme.ExecuteIssue(f.ctx, claim()))
	require.Equal(t, acmeclient.LetsEncrypt, seen.DirectoryURL)
	require.Equal(t, "acme-test@example.test", seen.Account.Email)
	require.Nil(t, seen.EAB)
	// Every node carrying the site stored the token before validation, then revoked it.
	placement, err := readPackageConfigPlacement(f.ctx, f.c, pkg, now)
	require.NoError(t, err)
	want, err := placement.nodes(f.ctx, f.c)
	require.NoError(t, err)
	require.NotEmpty(t, want)
	require.ElementsMatch(t, want, keys(queue.present))
	require.ElementsMatch(t, want, keys(queue.removed))
	for _, id := range want {
		require.Equal(t, acmeTokenPayload{Token: token, KeyAuthorization: token + ".TEST_ONLY_thumbprint"}, queue.present[id])
		require.Equal(t, acmeTokenPayload{Token: token, Remove: true}, queue.removed[id])
	}
	got, err := certs.Get(f.ctx, m506Customer, created.Id)
	require.NoError(t, err)
	require.Equal(t, pb.CertificateStatus_CERTIFICATE_STATUS_VALID, got.Status)
	require.Empty(t, got.LastError)
	require.Equal(t, 1, f.c.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(created.Id),
		certificatematerial.SlotEQ(certificatematerial.SlotACTIVE)).CountX(f.ctx))
	require.NoError(t, checkSiteCertificate(f.ctx, f.c, created.Id, uint64(m506Customer), []string{"www.example.test"}))
	// The registered account is kept sealed and reused next time.
	account := f.c.CDNSetting.Query().Where(cdnsetting.SectionEQ("acme"), cdnsetting.KeyEQ("account:LETSENCRYPT")).OnlyX(f.ctx)
	require.NotContains(t, *account.SecretCiphertext, "TEST-ONLY-KEY")
	stored, err := acme.readAccount(f.ctx, certificate.TypeLETSENCRYPT, "acme-test@example.test")
	require.NoError(t, err)
	require.Equal(t, "TEST-ONLY-KEY", stored.KeyPEM)
	require.NoError(t, f.c.Site.UpdateOneID(served.Id).SetCertificateID(created.Id).Exec(f.ctx))

	// §13: a failure keeps the reason and retries; the fifth attempt stops.
	again, err := certs.Issue(f.ctx, m506Customer, got.Id, got.Revision)
	require.NoError(t, err)
	require.Equal(t, pb.CertificateStatus_CERTIFICATE_STATUS_PENDING, again.Status)
	queue.fail = true
	job := claim()
	var retry *biz.TaskExecutionError
	require.ErrorAs(t, acme.ExecuteIssue(f.ctx, job), &retry)
	failed := f.c.Certificate.GetX(f.ctx, created.Id)
	require.Equal(t, certificate.StatusPENDING, failed.Status)
	require.Contains(t, failed.LastError, "ACME_TOKEN_NODE_FAILED")
	require.Equal(t, seen.Account.KeyPEM, "TEST-ONLY-KEY", "the stored account is reused")
	// R-CERT-01: the still-valid ACTIVE material is untouched by failures.
	require.Equal(t, 1, f.c.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(created.Id),
		certificatematerial.SlotEQ(certificatematerial.SlotACTIVE)).CountX(f.ctx))
	require.NoError(t, f.c.Outbox.UpdateOneID(job.ID).SetStatus(outbox.StatusRUNNING).Exec(f.ctx))
	last := *job
	last.Attempts = biz.MaxACMEAttempts
	var stop *biz.TaskCancellation
	require.ErrorAs(t, acme.ExecuteIssue(f.ctx, &last), &stop)
	require.Equal(t, "ACME_RETRY_LIMIT", stop.Reason)
	// R-CERT-05: the certificate still serves its ACTIVE material, so it
	// stays VALID with the error and automatic renewal backs off.
	stopped := f.c.Certificate.GetX(f.ctx, created.Id)
	require.Equal(t, certificate.StatusVALID, stopped.Status)
	require.Contains(t, stopped.LastError, "ACME_TOKEN_NODE_FAILED")
	require.NotNil(t, stopped.RenewRetryAt)
}

// M6-06 / §13, R-CERT-03, decision 0008: an administrator issues a wildcard
// for a customer through an operator DNS account; the TXT values are written
// with pkg/dnsprovider and removed afterwards.
func TestM606PostgresACMEDNS01(t *testing.T) {
	f := newM506(t)
	now := f.dns.repo.Nodes.Now()
	ca := newS6TestCA(t, now)
	certs := NewCertificateRepo(f.repo)
	certs.Roots = ca.pool
	require.NoError(t, f.c.CDNSetting.Create().SetSection("acme").SetKey("default").
		SetValueJSON(map[string]any{"email": "acme-test@example.test", "zerosslEabKid": ""}).Exec(f.ctx))
	cert := func(ref string, domains ...string) *pb.Certificate {
		return &pb.Certificate{Name: trans.Ptr("dns"), UserId: trans.Ptr(uint64(m506Customer)), Type: pb.CertificateType_CERTIFICATE_TYPE_LETSENCRYPT,
			Domains: domains, DnsApiRef: trans.Ptr(ref)}
	}
	account := fmt.Sprintf("dns_account:%d", f.dns.account.Id)
	_, err := certs.Create(f.ctx, 0, cert("dns_account:999999", "*.wild.example.test"))
	require.Equal(t, "CERTIFICATE_INVALID_DNS_API", s2Reason(t, err))
	// No site serves these names: DNS-01 proves control on its own.
	created, err := certs.Create(f.ctx, 0, cert(account, "*.wild.example.test", "wild.example.test"))
	require.NoError(t, err)
	require.Equal(t, account, created.GetDnsApiRef())

	acme := NewCertificateACME(certs, f.dns.repo.System, &m606Queue{c: f.c, present: map[uint64]acmeTokenPayload{}, removed: map[uint64]acmeTokenPayload{}})
	var seen []string
	acme.Obtain = func(ctx context.Context, req acmeclient.Request) (acmeclient.Result, error) {
		require.Nil(t, req.HTTP01)
		p, ok := req.DNS01.(*dnsTXT01)
		require.True(t, ok)
		for _, v := range []string{"TEST_ONLY_txt_wild", "TEST_ONLY_txt_base"} {
			require.NoError(t, p.present(ctx, "_acme-challenge.wild.example.test.", v))
		}
		for _, r := range f.dns.provider.rows {
			if r.Type == "TXT" {
				seen = append(seen, r.Values...)
			}
		}
		for _, v := range []string{"TEST_ONLY_txt_wild", "TEST_ONLY_txt_base"} {
			require.NoError(t, p.cleanUp(ctx, "_acme-challenge.wild.example.test.", v))
		}
		certPEM, keyPEM := ca.issue(t, 31, now, 90*24*time.Hour, req.Domains...)
		account := acmeclient.Account{Email: req.Account.Email, KeyPEM: "TEST-ONLY-KEY", Registration: `{"uri":"https://ca.example.test/acct/2"}`}
		return acmeclient.Result{CertificatePEM: certPEM, PrivateKeyPEM: keyPEM, Account: account}, nil
	}
	job, err := f.dns.repo.System.ClaimTask(f.ctx, now, []string{biz.CertificateIssueTask})
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, acme.ExecuteIssue(f.ctx, job))
	require.ElementsMatch(t, []string{"TEST_ONLY_txt_wild", "TEST_ONLY_txt_base"}, seen)
	for _, r := range f.dns.provider.rows {
		require.NotEqual(t, "TXT", r.Type, "challenge records are removed")
	}
	got, err := certs.Get(f.ctx, 0, created.Id)
	require.NoError(t, err)
	require.Equal(t, pb.CertificateStatus_CERTIFICATE_STATUS_VALID, got.Status)
}
