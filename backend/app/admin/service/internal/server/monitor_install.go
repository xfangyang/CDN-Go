package server

import (
	"bytes"
	conf "cdn-go/api/gen/go/cdn/conf/v1"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/monitorinstaller"
	"cdn-go/pkg/nodeartifacts"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"net"
	"net/url"
	"strings"
)

type MonitorBootstrapTrust struct{ MasterURL, CASHA256, ReleasePublicKeySHA256, InstallerSHA256 string }

// M4-05 trust readiness is independent of the three node components.
func MonitorInstallationReadiness(comm *conf.MasterCommunication, publicURL, releaseKeyFile string, catalog *data.MonitorArtifactCatalog) (*MonitorBootstrapTrust, string) {
	if comm == nil || publicURL == "" {
		return nil, "INSTALLATION_COMMUNICATION_UNCONFIGURED"
	}
	u, err := url.Parse(publicURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Opaque != "" {
		return nil, "INSTALLATION_COMMUNICATION_INVALID"
	}
	if u.Hostname() == "*" || net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsUnspecified() {
		return nil, "INSTALLATION_COMMUNICATION_INVALID"
	}
	if u.Port() != "" {
		if _, err = listenerPort(u.Host); err != nil {
			return nil, "INSTALLATION_COMMUNICATION_INVALID"
		}
	}
	if allowDevelopmentCommunicationHTTP && comm.InsecureDevelopmentHttp {
		return nil, "INSTALLATION_TLS_REQUIRED"
	}
	pair, leaf, err := loadPrivateTLS(comm.CertFile, comm.KeyFile)
	if err != nil {
		return nil, "INSTALLATION_TRUST_INVALID"
	}
	ca, err := crypto.ReadPrivateFile(comm.CaFile, 1<<20)
	if err != nil {
		return nil, "INSTALLATION_TRUST_INVALID"
	}
	block, rest := pem.Decode(ca)
	if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, "INSTALLATION_TRUST_INVALID"
	}
	root, err := x509.ParseCertificate(block.Bytes)
	if err != nil || !root.IsCA || !root.BasicConstraintsValid || root.KeyUsage&x509.KeyUsageCertSign == 0 {
		return nil, "INSTALLATION_TRUST_INVALID"
	}
	roots, intermediates := x509.NewCertPool(), x509.NewCertPool()
	roots.AddCert(root)
	for _, raw := range pair.Certificate[1:] {
		cert, e := x509.ParseCertificate(raw)
		if e != nil {
			return nil, "INSTALLATION_TRUST_INVALID"
		}
		intermediates.AddCert(cert)
	}
	if _, err = leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates, DNSName: u.Hostname(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return nil, "INSTALLATION_TRUST_INVALID"
	}
	key, err := nodeartifacts.LoadPublicKey(releaseKeyFile)
	if err != nil {
		return nil, "INSTALLATION_RELEASE_KEY_INVALID"
	}
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return nil, "INSTALLATION_RELEASE_KEY_INVALID"
	}
	keyDigest := sha256.Sum256(der)
	keySHA := hex.EncodeToString(keyDigest[:])
	if catalog == nil || keySHA != catalog.VerificationKeySHA256() {
		return nil, "INSTALLATION_RELEASE_KEY_INVALID"
	}
	if !bytes.HasPrefix(monitorinstaller.Script, []byte("#!/bin/sh\n")) {
		return nil, "INSTALLATION_SCRIPT_UNAVAILABLE"
	}
	caDigest, scriptDigest := sha256.Sum256(block.Bytes), sha256.Sum256(monitorinstaller.Script)
	return &MonitorBootstrapTrust{MasterURL: strings.TrimSuffix(u.String(), "/"), CASHA256: hex.EncodeToString(caDigest[:]), ReleasePublicKeySHA256: keySHA, InstallerSHA256: hex.EncodeToString(scriptDigest[:])}, ""
}
