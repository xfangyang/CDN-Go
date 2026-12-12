//go:build integration

package data

import (
	"bytes"
	"encoding/base64"
	"slices"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// S6 / R-CERT-02, §9.9 HTTPS: a bound certificate and the HTTPS tab reach the
// node bundle; binding checks ownership and SAN coverage.
func TestS6PostgresSiteHTTPS(t *testing.T) {
	f := newM506(t)
	now := f.dns.repo.Nodes.Now()
	ca := newS6TestCA(t, now)
	certs := NewCertificateRepo(f.repo)
	certs.Roots = ca.pool
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	configs := &NodeConfigRepo{Store: f.dns.repo.Nodes, System: f.dns.repo.System,
		Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}, SiteSnapshotSource{Packages: f.repo, Certificates: certs}}}
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)

	upload := func(owner uint32, serial int64, names ...string) *pb.Certificate {
		t.Helper()
		c, k := ca.issue(t, serial, now, 90*24*time.Hour, names...)
		out, err := certs.Create(f.ctx, owner, &pb.Certificate{Name: trans.Ptr("TEST ONLY"), CertificatePem: &c, PrivateKeyPem: &k})
		require.NoError(t, err)
		return out
	}
	mine := upload(m506Customer, 20, "www.example.test", "*.example.test")
	foreign := upload(m506Other, 21, "www.example.test")

	https := func(domains ...string) *pb.Site {
		s := s2Site(pkg, domains...)
		s.HttpsEnabled, s.HttpsPorts, s.CertificateId = trans.Ptr(true), []uint32{443}, trans.Ptr(mine.Id)
		s.Https = &pb.SiteHTTPS{ForceHttps: true, Hsts: true}
		return s
	}
	// Ownership and SAN coverage. / R-CERT-02
	bad := https("www.example.test")
	bad.CertificateId = trans.Ptr(foreign.Id)
	_, err := sites.Create(f.ctx, m506Customer, bad)
	require.Equal(t, "SITE_CERTIFICATE_NOT_FOUND", s2Reason(t, err))
	_, err = sites.Create(f.ctx, m506Customer, https("www.example.test", "a.b.example.test"))
	require.Equal(t, "SITE_CERTIFICATE_MISMATCH", s2Reason(t, err))
	// Force HTTPS needs the HTTP listener.
	bad = https("www.example.test")
	bad.HttpEnabled = trans.Ptr(false)
	_, err = sites.Create(f.ctx, m506Customer, bad)
	require.Error(t, err)

	created, err := sites.Create(f.ctx, m506Customer, https("www.example.test", "img.example.test"))
	require.NoError(t, err)
	require.Equal(t, mine.Id, created.GetCertificateId())
	require.True(t, created.Https.GetForceHttps())
	require.EqualValues(t, 443, created.Https.GetRedirectPort())
	require.True(t, created.Https.GetHttp2(), "HTTP/2 on by default")

	row, err := nodeRow(f.ctx, f.c, f.nodes[0].ID)
	require.NoError(t, err)
	b, required, err := configs.snapshotInputs(f.ctx, f.c, row, configbundle.Keys{})
	require.NoError(t, err)
	require.Len(t, b.Sites, 1)
	require.Len(t, b.Certificates, 1)
	site, err := configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.Equal(t, []int{443}, site.HTTPSPorts)
	require.Equal(t, &configbundle.HTTPSOptions{ForceHTTPS: true, RedirectPort: 443, HSTS: true, HTTP2: true}, site.HTTPS)
	cert, err := configbundle.ParseCertificate(b.Certificates[0])
	require.NoError(t, err)
	require.Equal(t, site.CertificateID, cert.ID)
	require.True(t, slices.Contains(required, configbundle.SiteHTTPSCapability))
	b.Keys = configbundle.Keys{Day: "2026-12-12", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))} // Test-only key.
	require.NoError(t, b.Validate())

	// A domain change must stay covered by the bound certificate.
	_, err = sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: created.Id, Revision: created.Revision,
		Data: &pb.Site{Domains: []string{"shop.other.test"}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"domains"}}})
	require.Equal(t, "SITE_CERTIFICATE_MISMATCH", s2Reason(t, err))

	// Unbinding drops HTTPS on the node while HTTP keeps serving.
	updated, err := sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: created.Id, Revision: created.Revision,
		Data: &pb.Site{CertificateId: trans.Ptr(uint64(0)), Https: &pb.SiteHTTPS{}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"certificate_id", "https"}}})
	require.NoError(t, err)
	require.Zero(t, updated.GetCertificateId())
	b, _, err = configs.snapshotInputs(f.ctx, f.c, row, configbundle.Keys{})
	require.NoError(t, err)
	require.Empty(t, b.Certificates)
	site, err = configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.Empty(t, site.HTTPSPorts)
	require.Nil(t, site.HTTPS)
}
