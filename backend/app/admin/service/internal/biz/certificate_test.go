package biz

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

type s6Issued struct {
	certPEM, keyPEM string
	cert            *x509.Certificate
	key             *ecdsa.PrivateKey
}

// s6Issue creates test-only certificates; parent nil means self-signed.
func s6Issue(t *testing.T, tpl *x509.Certificate, parent *s6Issued) s6Issued {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	signer, signerCert := key, tpl
	if parent != nil {
		signer, signerCert = parent.key, parent.cert
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, signerCert, &key.PublicKey, signer)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	raw, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	return s6Issued{certPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		keyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: raw})), cert: cert, key: key}
}

func s6Template(serial int64, names []string, now time.Time) *x509.Certificate {
	return &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "TEST ONLY"},
		DNSNames: names, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(90 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
}

// s6Chain returns a root pool, an intermediate and a leaf signed by it.
func s6Chain(t *testing.T, now time.Time, names ...string) (*x509.CertPool, s6Issued, s6Issued) {
	t.Helper()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY ROOT"}, IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(365 * 24 * time.Hour)}
	root := s6Issue(t, ca, nil)
	mid := *ca
	mid.SerialNumber, mid.Subject = big.NewInt(2), pkix.Name{CommonName: "TEST ONLY INTERMEDIATE"}
	intermediate := s6Issue(t, &mid, &root)
	leaf := s6Issue(t, s6Template(3, names, now), &intermediate)
	pool := x509.NewCertPool()
	pool.AddCert(root.cert)
	return pool, intermediate, leaf
}

func s6Reason(t *testing.T, err error) string {
	t.Helper()
	require.Error(t, err)
	return kerrors.Reason(err)
}

// R-CERT-02 / M6-slice S6: chain, usage, SAN, key match and validity.
func TestS6VerifyUploadedCertificate(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	roots, intermediate, leaf := s6Chain(t, now, "www.example.test", "*.Example.test")
	chain := leaf.certPEM + intermediate.certPEM

	got, err := VerifyUploadedCertificate(chain, leaf.keyPEM, now, roots)
	require.NoError(t, err)
	require.Equal(t, []string{"www.example.test", "*.example.test"}, got.Domains)
	require.Len(t, got.Fingerprint, 64)
	require.Equal(t, leaf.cert.NotAfter.UTC(), got.NotAfter)

	// Missing intermediate: chain cannot be built.
	require.Equal(t, "CERTIFICATE_INVALID_CHAIN", s6Reason(t, func() error { _, e := VerifyUploadedCertificate(leaf.certPEM, leaf.keyPEM, now, roots); return e }()))
	// Untrusted root.
	require.Equal(t, "CERTIFICATE_INVALID_CHAIN", s6Reason(t, func() error { _, e := VerifyUploadedCertificate(chain, leaf.keyPEM, now, x509.NewCertPool()); return e }()))
	// Key of another certificate.
	require.Equal(t, "CERTIFICATE_KEY_MISMATCH", s6Reason(t, func() error { _, e := VerifyUploadedCertificate(chain, intermediate.keyPEM, now, roots); return e }()))
	// Expired and not yet valid.
	require.Equal(t, "CERTIFICATE_EXPIRED", s6Reason(t, func() error {
		_, e := VerifyUploadedCertificate(chain, leaf.keyPEM, now.Add(100*24*time.Hour), roots)
		return e
	}()))
	require.Equal(t, "CERTIFICATE_EXPIRED", s6Reason(t, func() error {
		_, e := VerifyUploadedCertificate(chain, leaf.keyPEM, now.Add(-2*time.Hour), roots)
		return e
	}()))
	// Garbage and empty input.
	require.Equal(t, "CERTIFICATE_INVALID_PEM", s6Reason(t, func() error { _, e := VerifyUploadedCertificate("TEST ONLY", leaf.keyPEM, now, roots); return e }()))
	require.Equal(t, "CERTIFICATE_INVALID_PEM", s6Reason(t, func() error { _, e := VerifyUploadedCertificate("", "", now, roots); return e }()))

	// Client-auth-only usage.
	tpl := s6Template(4, []string{"www.example.test"}, now)
	tpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	client := s6Issue(t, tpl, &intermediate)
	require.Equal(t, "CERTIFICATE_INVALID_USAGE", s6Reason(t, func() error {
		_, e := VerifyUploadedCertificate(client.certPEM+intermediate.certPEM, client.keyPEM, now, roots)
		return e
	}()))
	// CN only, no SAN.
	cnOnly := s6Issue(t, s6Template(5, nil, now), &intermediate)
	require.Equal(t, "CERTIFICATE_INVALID_SAN", s6Reason(t, func() error {
		_, e := VerifyUploadedCertificate(cnOnly.certPEM+intermediate.certPEM, cnOnly.keyPEM, now, roots)
		return e
	}()))
	// A CA certificate is not a server certificate.
	require.Equal(t, "CERTIFICATE_INVALID_USAGE", s6Reason(t, func() error {
		_, e := VerifyUploadedCertificate(intermediate.certPEM, intermediate.keyPEM, now, roots)
		return e
	}()))
}

func TestS6CertificateCovers(t *testing.T) {
	sans := []string{"example.test", "*.example.test"}
	require.True(t, CertificateCovers(sans, "example.test"))
	require.True(t, CertificateCovers(sans, "www.example.test"))
	require.False(t, CertificateCovers(sans, "a.b.example.test"), "wildcard covers one label")
	require.False(t, CertificateCovers(sans, "other.test"))
	require.True(t, CertificateCovers(sans, "*.example.test"))
	require.False(t, CertificateCovers([]string{"*.example.test"}, "*.a.example.test"))
}

// R-CERT-07: the most generous package in term applies; 0 or no package
// means unlimited.
func TestRCERT07CertificateLimit(t *testing.T) {
	for _, c := range []struct {
		in      []uint32
		limit   uint32
		limited bool
	}{
		{nil, 0, false},
		{[]uint32{0}, 0, false},
		{[]uint32{5, 0}, 0, false},
		{[]uint32{5}, 5, true},
		{[]uint32{5, 20, 3}, 20, true},
	} {
		limit, limited := CertificateLimit(c.in)
		if limit != c.limit || limited != c.limited {
			t.Fatalf("CertificateLimit(%v) = %d,%v want %d,%v", c.in, limit, limited, c.limit, c.limited)
		}
	}
}
