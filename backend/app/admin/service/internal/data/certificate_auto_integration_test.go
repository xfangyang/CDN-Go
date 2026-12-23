//go:build integration

package data

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/certificate"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/pkg/acmeclient"

	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

// M6-07 / R-CERT-04: one click checks the CNAME, creates or reuses the site's
// own certificate for its non-wildcard domains, and binds it with HTTPS on
// 443 (HTTP/2 on, no forced HTTPS, no HSTS) once issued.
func TestRCERT04PostgresOneClickCertificate(t *testing.T) {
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
	wild, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "*.img.example.test"))
	require.NoError(t, err)
	served, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "www.example.test", "api.example.test"))
	require.NoError(t, err)
	require.False(t, served.GetHttpsEnabled())
	require.NoError(t, f.dns.repo.System.Initialize(f.ctx))
	require.NoError(t, f.c.CDNSetting.Update().Where(cdnsetting.SectionEQ("acme"), cdnsetting.KeyEQ("default")).
		SetValueJSON(map[string]any{"email": "acme-test@example.test", "zerosslEabKid": ""}).Exec(f.ctx))
	sold := f.c.UserPackage.GetX(f.ctx, pkg.ID)
	resolved := map[string]string{"www.example.test": sold.CnameFqdn + ".", "api.example.test": "elsewhere.example.net."}
	certs.LookupCNAME = func(_ context.Context, host string) (string, error) {
		if v, ok := resolved[host]; ok {
			return v, nil
		}
		return "", errors.New("TEST_ONLY no such host")
	}
	// R-CERT-04: the site list says what each site's certificate is doing. / 列表带证书状态。
	listed := func() *pb.SiteCertificate {
		page, err := sites.List(f.ctx, m506Customer, &paging.PagingRequest{})
		require.NoError(t, err)
		for _, item := range page.Items {
			if item.Id == served.Id {
				return item.Certificate
			}
		}
		t.Fatal("site missing from the list")
		return nil
	}
	require.Nil(t, listed())
	apply := func(owner uint32) (*pb.Certificate, error) {
		return certs.ApplySiteCertificate(f.ctx, owner, &pb.ApplySiteCertificateRequest{SiteId: served.Id})
	}

	// A wildcard name needs a DNS-01 certificate.
	_, err = certs.ApplySiteCertificate(f.ctx, m506Customer, &pb.ApplySiteCertificateRequest{SiteId: wild.Id})
	require.Equal(t, "CERTIFICATE_WILDCARD_NEEDS_DNS", s2Reason(t, err))
	// The CNAME must point at this package (or its line) for every name.
	_, err = apply(m506Customer)
	require.Equal(t, "CERTIFICATE_CNAME_NOT_READY", s2Reason(t, err))
	resolved["api.example.test"] = sold.LineFqdn
	_, err = apply(m506Other)
	require.Equal(t, "SITE_NOT_FOUND", s2Reason(t, err), "another user's site")

	created, err := apply(m506Customer)
	require.NoError(t, err)
	require.Equal(t, []string{"api.example.test", "www.example.test"}, created.Domains)
	row := f.c.Certificate.GetX(f.ctx, created.Id)
	require.True(t, row.SiteBoundAuto)
	require.Equal(t, served.Id, row.AutoSiteID)
	require.True(t, row.AutoRenew)
	_, err = apply(m506Customer)
	require.Equal(t, "CERTIFICATE_ISSUING", s2Reason(t, err), "no second run while issuing")
	require.Equal(t, pb.CertificateStatus_CERTIFICATE_STATUS_PENDING, listed().GetStatus())
	require.False(t, listed().GetBound())

	acme := NewCertificateACME(certs, f.dns.repo.System, &m606Queue{c: f.c, present: map[uint64]acmeTokenPayload{}, removed: map[uint64]acmeTokenPayload{}})
	acme.Obtain = func(_ context.Context, req acmeclient.Request) (acmeclient.Result, error) {
		certPEM, keyPEM := ca.issue(t, 60, now, 90*24*time.Hour, req.Domains...)
		return acmeclient.Result{CertificatePEM: certPEM, PrivateKeyPEM: keyPEM,
			Account: acmeclient.Account{Email: req.Account.Email, KeyPEM: "TEST-ONLY-KEY", Registration: `{"uri":"https://ca.example.test/acct/4"}`}}, nil
	}
	job, err := f.dns.repo.System.ClaimTask(f.ctx, f.dns.repo.Nodes.Now(), []string{biz.CertificateIssueTask})
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, acme.ExecuteIssue(f.ctx, job))

	bound, err := sites.Get(f.ctx, m506Customer, served.Id)
	require.NoError(t, err)
	require.Empty(t, f.c.Certificate.GetX(f.ctx, created.Id).LastError)
	require.Equal(t, created.Id, bound.GetCertificateId())
	require.True(t, bound.GetHttpsEnabled())
	require.Equal(t, []uint32{443}, bound.HttpsPorts)
	require.True(t, bound.GetHttps().GetHttp2())
	require.False(t, bound.GetHttps().GetForceHttps())
	require.False(t, bound.GetHttps().GetHsts())
	require.Equal(t, certificate.StatusVALID, f.c.Certificate.GetX(f.ctx, created.Id).Status)
	require.Empty(t, f.c.Certificate.GetX(f.ctx, created.Id).LastError)

	require.Equal(t, pb.CertificateStatus_CERTIFICATE_STATUS_VALID, listed().GetStatus())
	require.True(t, listed().GetBound())
	require.NotNil(t, listed().GetNotAfter())

	// A repeat click reuses the same certificate.
	again, err := apply(m506Customer)
	require.NoError(t, err)
	require.Equal(t, created.Id, again.Id)
	require.Equal(t, 1, f.c.Certificate.Query().Where(certificate.AutoSiteIDEQ(served.Id)).CountX(f.ctx))
}
