// Package testtls creates disposable local TLS material; never used by production wiring.
package testtls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

type Material struct {
	CAFile, CertFile, KeyFile, SPKI string
	Roots                           *x509.CertPool
}

// Write uses a visibly fake deterministic leaf solely so the test browser can pin its SPKI.
// The temporary CA is random; all Go and Node clients explicitly trust it and verify hostnames.
func Write(dir string, names ...string) (m Material, err error) {
	if err = os.MkdirAll(dir, 0700); err != nil {
		return m, err
	}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return m, err
	}
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY M2-08 temporary CA"}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(4 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return m, err
	}
	// Preserve the generated SubjectKeyId so leaf AuthorityKeyId disambiguates
	// independently generated local roots with the same test-only subject.
	ca, err = x509.ParseCertificate(caDER)
	if err != nil {
		return m, err
	}
	seed := sha256.Sum256([]byte("TEST ONLY M2-08 disposable TLS leaf"))
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), seed[:])
	if err != nil {
		return m, err
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "TEST ONLY M2-08 local server"}, DNSNames: names, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(3 * time.Hour), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, key.Public(), caKey)
	if err != nil {
		return m, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return m, err
	}
	defer clear(keyDER)
	m.CAFile, m.CertFile, m.KeyFile = filepath.Join(dir, "test-only-ca.pem"), filepath.Join(dir, "test-only-cert.pem"), filepath.Join(dir, "test-only-key.pem")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	for path, data := range map[string][]byte{m.CAFile: caPEM, m.CertFile: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), m.KeyFile: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})} {
		if err = os.WriteFile(path, data, 0600); err != nil {
			return m, err
		}
	}
	m.Roots = x509.NewCertPool()
	m.Roots.AppendCertsFromPEM(caPEM)
	spki, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		return m, err
	}
	digest := sha256.Sum256(spki)
	m.SPKI = base64.StdEncoding.EncodeToString(digest[:])
	return m, nil
}
