package client

import (
	"cdn-go/agent/internal/config"
	"cdn-go/pkg/crypto"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

func NewHTTP(cfg config.Config) (*http.Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	u, _ := url.Parse(cfg.MasterURL)
	transport := &http.Transport{Proxy: nil, MaxResponseHeaderBytes: 64 << 10, ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: time.Minute}
	if u.Scheme == "http" {
		if !allowDevelopmentHTTP || !cfg.InsecureDevelopmentHTTP {
			return nil, fmt.Errorf("AGENT_HTTPS_REQUIRED")
		}
	} else {
		raw, err := crypto.ReadPrivateFile(cfg.CAFile, 1<<20)
		if err != nil {
			return nil, err
		}
		block, rest := pem.Decode(raw)
		if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
			return nil, fmt.Errorf("AGENT_CA_INVALID")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !cert.IsCA || !cert.BasicConstraintsValid || cert.KeyUsage&x509.KeyUsageCertSign == 0 {
			return nil, fmt.Errorf("AGENT_CA_INVALID")
		}
		digest := sha256.Sum256(cert.Raw)
		if hex.EncodeToString(digest[:]) != cfg.CASHA256 {
			return nil, fmt.Errorf("AGENT_CA_FINGERPRINT_MISMATCH")
		}
		roots := x509.NewCertPool()
		roots.AddCert(cert)
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	}
	return &http.Client{Transport: transport, Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return fmt.Errorf("AGENT_REDIRECT_REJECTED") }}, nil
}
