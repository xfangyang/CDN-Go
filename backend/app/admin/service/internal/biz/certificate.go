package biz

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"slices"
	"strings"
	"time"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// CertificateError maps certificate reasons to HTTP classes. / §9.10
func CertificateError(reason string) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("CERTIFICATE_"+reason, "证书不存在")
	case "CONFLICT_REVISION", "IN_USE":
		return kerrors.Conflict("CERTIFICATE_"+reason, "证书已被修改或正在被网站使用")
	case "LIMIT_EXCEEDED":
		return kerrors.Forbidden("CERTIFICATE_"+reason, "证书数量已达到套餐上限")
	case "INVALID_NAME":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "请填写证书名称，长度不超过 128 字节")
	default:
		return kerrors.BadRequest("CERTIFICATE_"+reason, "证书或私钥无效")
	}
}

// CertificateNameLimit bounds a certificate name in bytes.
const CertificateNameLimit = 128

// CertificateName is the stored name of a new certificate: what the user typed,
// or the first domain when the name is left empty.
func CertificateName(name string, domains []string) string {
	if name = strings.TrimSpace(name); name != "" || len(domains) == 0 {
		return name
	}
	// Normalised domains are ASCII, so a byte cut keeps valid text.
	return truncate(domains[0], CertificateNameLimit)
}

// CertificateMaterialAAD binds sealed PEM to one certificate, slot and part.
func CertificateMaterialAAD(id uint64, slot, part string) string {
	return fmt.Sprintf("master:certificate:%d:%s:%s", id, slot, part)
}

// UploadedCertificate is the verified result of an upload.
type UploadedCertificate struct {
	CertificatePEM string // leaf first, then intermediates, re-encoded
	PrivateKeyPEM  string
	Domains        []string
	NotBefore      time.Time
	NotAfter       time.Time
	Issuer         string
	Fingerprint    string // SHA-256 of the leaf DER, hex
}

// Upload limits (spec silent). / M6-slice S6
const (
	CertificatePEMLimit = 64 << 10
	CertificateKeyLimit = 16 << 10
	CertificateChainMax = 8
)

// VerifyUploadedCertificate enforces R-CERT-02: chain, usage, SAN, key match
// and validity. roots nil means the system pool. The leaf must come first.
func VerifyUploadedCertificate(certPEM, keyPEM string, now time.Time, roots *x509.CertPool) (UploadedCertificate, error) {
	if certPEM == "" || keyPEM == "" || len(certPEM) > CertificatePEMLimit || len(keyPEM) > CertificateKeyLimit {
		return UploadedCertificate{}, CertificateError("INVALID_PEM")
	}
	var chain []*x509.Certificate
	rest := []byte(strings.TrimSpace(certPEM))
	for len(rest) > 0 {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil || block.Type != "CERTIFICATE" || len(chain) == CertificateChainMax {
			return UploadedCertificate{}, CertificateError("INVALID_PEM")
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return UploadedCertificate{}, CertificateError("INVALID_PEM")
		}
		chain = append(chain, c)
		rest = []byte(strings.TrimSpace(string(rest)))
	}
	if len(chain) == 0 {
		return UploadedCertificate{}, CertificateError("INVALID_PEM")
	}
	leaf := chain[0]
	if leaf.IsCA {
		return UploadedCertificate{}, CertificateError("INVALID_USAGE")
	}
	if len(leaf.ExtKeyUsage) > 0 && !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageServerAuth) && !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageAny) {
		return UploadedCertificate{}, CertificateError("INVALID_USAGE")
	}
	if leaf.KeyUsage != 0 && leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return UploadedCertificate{}, CertificateError("INVALID_USAGE")
	}
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return UploadedCertificate{}, CertificateError("EXPIRED")
	}
	// SAN only: a CN-only certificate is not accepted by browsers.
	domains := []string{}
	for _, name := range leaf.DNSNames {
		d, err := NormalizeSiteDomain(name)
		if err != nil {
			return UploadedCertificate{}, CertificateError("INVALID_SAN")
		}
		if !slices.Contains(domains, d.Domain) {
			domains = append(domains, d.Domain)
		}
	}
	if len(domains) == 0 {
		return UploadedCertificate{}, CertificateError("INVALID_SAN")
	}
	intermediates := x509.NewCertPool()
	for _, c := range chain[1:] {
		intermediates.AddCert(c)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates, CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return UploadedCertificate{}, CertificateError("INVALID_CHAIN")
	}
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil || pair.PrivateKey == nil {
		return UploadedCertificate{}, CertificateError("KEY_MISMATCH")
	}
	var out strings.Builder
	for _, c := range chain {
		_ = pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	sum := sha256.Sum256(leaf.Raw)
	return UploadedCertificate{CertificatePEM: out.String(), PrivateKeyPEM: strings.TrimSpace(keyPEM) + "\n", Domains: domains,
		NotBefore: leaf.NotBefore.UTC(), NotAfter: leaf.NotAfter.UTC(), Issuer: truncate(leaf.Issuer.String(), 512),
		Fingerprint: hex.EncodeToString(sum[:])}, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// CertificateCovers reports whether the SAN list covers a site domain, with
// one-label wildcard matching as browsers do. / R-CERT-02 binding
func CertificateCovers(sans []string, domain string) bool {
	for _, san := range sans {
		if san == domain {
			return true
		}
		if rest, ok := strings.CutPrefix(san, "*."); ok && !strings.HasPrefix(domain, "*.") {
			if i := strings.IndexByte(domain, '.'); i > 0 && domain[i+1:] == rest {
				return true
			}
		}
	}
	return false
}

// CertificateLimit combines the cert_limit of a user's packages that are in
// term: the most generous one applies and 0 means unlimited. With no package
// in term nothing limits the count, since no site can serve a certificate
// then. / R-CERT-07
func CertificateLimit(limits []uint32) (limit uint32, limited bool) {
	if len(limits) == 0 {
		return 0, false
	}
	for _, l := range limits {
		if l == 0 {
			return 0, false
		}
		limit = max(limit, l)
	}
	return limit, true
}
