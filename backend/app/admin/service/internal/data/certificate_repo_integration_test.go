//go:build integration

package data

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/certificatematerial"

	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// s6TestCA issues test-only leaf certificates from a throwaway root.
type s6TestCA struct {
	pool *x509.CertPool
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newS6TestCA(t *testing.T, now time.Time) s6TestCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY ROOT"}, IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(400 * 24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return s6TestCA{pool: pool, cert: cert, key: key}
}

func (ca s6TestCA) issue(t *testing.T, serial int64, now time.Time, ttl time.Duration, names ...string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "TEST ONLY"}, DNSNames: names,
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(ttl), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca.cert, &key.PublicKey, ca.key)
	require.NoError(t, err)
	raw, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: raw}))
}

// S6 / R-CERT-01/02, §8.8: upload, sealed storage, ownership, replacement and deletion.
func TestS6PostgresCertificateLifecycle(t *testing.T) {
	f := newM506(t)
	now := f.dns.repo.Nodes.Now()
	ca := newS6TestCA(t, now)
	certs := NewCertificateRepo(f.repo)
	certs.Roots = ca.pool
	certPEM, keyPEM := ca.issue(t, 10, now, 90*24*time.Hour, "www.example.test", "example.test")

	// Admin must name a real customer; a user uploads for themself.
	_, err := certs.Create(f.ctx, 0, &pb.Certificate{Name: trans.Ptr("x"), CertificatePem: &certPEM, PrivateKeyPem: &keyPEM})
	require.Equal(t, "CERTIFICATE_INVALID_OWNER", s2Reason(t, err))
	created, err := certs.Create(f.ctx, m506Customer, &pb.Certificate{Name: trans.Ptr(" main "), CertificatePem: &certPEM, PrivateKeyPem: &keyPEM})
	require.NoError(t, err)
	require.Equal(t, "main", created.GetName())
	require.Equal(t, []string{"www.example.test", "example.test"}, created.Domains)
	require.Equal(t, pb.CertificateStatus_CERTIFICATE_STATUS_VALID, created.Status)
	require.Empty(t, created.GetPrivateKeyPem(), "keys are write-only")
	// R-CERT-02: an empty name falls back to the first domain.
	otherPEM, otherKey := ca.issue(t, 11, now, 90*24*time.Hour, "blank.example.test")
	unnamed, err := certs.Create(f.ctx, m506Customer, &pb.Certificate{CertificatePem: &otherPEM, PrivateKeyPem: &otherKey})
	require.NoError(t, err)
	require.Equal(t, "blank.example.test", unnamed.GetName())
	require.NoError(t, certs.Delete(f.ctx, m506Customer, unnamed.GetId(), unnamed.GetRevision()))
	require.Empty(t, created.GetCertificatePem())

	// Material is sealed, never stored in clear, and opens only with its AAD.
	material := f.c.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(created.Id)).OnlyX(f.ctx)
	require.NotContains(t, material.KeyPemCiphertext, "PRIVATE KEY")
	require.NotContains(t, material.CertPemCiphertext, "CERTIFICATE")
	openCert, openKey, err := certs.ServingMaterial(f.ctx, f.c, created.Id)
	require.NoError(t, err)
	require.Equal(t, strings.TrimSpace(certPEM), strings.TrimSpace(openCert))
	require.Equal(t, strings.TrimSpace(keyPEM), strings.TrimSpace(openKey))

	// Ownership isolation.
	_, err = certs.Get(f.ctx, m506Other, created.Id)
	require.Equal(t, "CERTIFICATE_NOT_FOUND", s2Reason(t, err))
	list, err := certs.List(f.ctx, m506Other, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Zero(t, list.Total)
	list, err = certs.List(f.ctx, 0, &paging.PagingRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 1, list.Total)

	// R-CERT-02: invalid uploads are rejected before anything is stored.
	otherCert, _ := ca.issue(t, 11, now, 90*24*time.Hour, "www.example.test")
	_, err = certs.Create(f.ctx, m506Customer, &pb.Certificate{Name: trans.Ptr("bad"), CertificatePem: &otherCert, PrivateKeyPem: &keyPEM})
	require.Equal(t, "CERTIFICATE_KEY_MISMATCH", s2Reason(t, err))
	require.Equal(t, 1, f.c.Certificate.Query().CountX(f.ctx))

	// Replacement keeps the old material as PREVIOUS and bumps the generation.
	soon, soonKey := ca.issue(t, 12, now, 10*24*time.Hour, "www.example.test", "example.test")
	updated, err := certs.Update(f.ctx, m506Customer, &pb.UpdateCertificateRequest{Id: created.Id, Revision: created.Revision,
		Data: &pb.Certificate{CertificatePem: &soon, PrivateKeyPem: &soonKey}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"material"}}})
	require.NoError(t, err)
	require.Equal(t, pb.CertificateStatus_CERTIFICATE_STATUS_EXPIRING, updated.Status, "within 30 days")
	require.Equal(t, 2, f.c.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(created.Id)).CountX(f.ctx))
	active := f.c.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(created.Id),
		certificatematerial.SlotEQ(certificatematerial.SlotACTIVE)).OnlyX(f.ctx)
	require.EqualValues(t, 2, active.Generation)
	openCert, _, err = certs.ServingMaterial(f.ctx, f.c, created.Id)
	require.NoError(t, err)
	require.Equal(t, strings.TrimSpace(soon), strings.TrimSpace(openCert))

	// Stale revision and foreign owner.
	_, err = certs.Update(f.ctx, m506Customer, &pb.UpdateCertificateRequest{Id: created.Id, Revision: created.Revision,
		Data: &pb.Certificate{Name: trans.Ptr("n")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}})
	require.Equal(t, "CERTIFICATE_CONFLICT_REVISION", s2Reason(t, err))
	require.Equal(t, "CERTIFICATE_NOT_FOUND", s2Reason(t, certs.Delete(f.ctx, m506Other, created.Id, updated.Revision)))

	// A certificate used by a live site cannot be deleted.
	pkg := f.open(t, m506Customer, 72*time.Hour)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	s, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "www.example.test"))
	require.NoError(t, err)
	require.NoError(t, f.c.Site.UpdateOneID(s.Id).SetCertificateID(created.Id).Exec(f.ctx))
	require.Equal(t, "CERTIFICATE_IN_USE", s2Reason(t, certs.Delete(f.ctx, m506Customer, created.Id, updated.Revision)))
	// A replacement must keep covering the bound site's domains.
	narrow, narrowKey := ca.issue(t, 13, now, 90*24*time.Hour, "other.example.test")
	_, err = certs.Update(f.ctx, m506Customer, &pb.UpdateCertificateRequest{Id: created.Id, Revision: updated.Revision,
		Data: &pb.Certificate{CertificatePem: &narrow, PrivateKeyPem: &narrowKey}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"material"}}})
	require.Equal(t, "CERTIFICATE_SAN_MISMATCH", s2Reason(t, err))
	require.NoError(t, f.c.Site.UpdateOneID(s.Id).SetCertificateID(0).Exec(f.ctx))
	require.NoError(t, certs.Delete(f.ctx, m506Customer, created.Id, updated.Revision))
	require.Zero(t, f.c.CertificateMaterial.Query().CountX(f.ctx))
}
