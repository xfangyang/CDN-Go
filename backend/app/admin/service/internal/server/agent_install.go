package server

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/pem"
	"net"
	"net/url"
	"strings"

	conf "cdn-go/api/gen/go/cdn/conf/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/nodeartifacts"
)

//go:embed agentassets/install.sh
var nodeInstaller []byte

const nodeInstallerOperation = "/cdn.agent.service.v1.AgentService/Installer"

// M3-10/U-038: bootstrap readiness is a deployment fact, not VM certification.
// The public endpoint is explicit: a bind address, portal Host or proxy header
// cannot identify the address reachable from a node behind NAT.
func NodeInstallationReadiness(comm *conf.MasterCommunication, publicURL, releaseKeyFile string, catalog *nodeartifacts.Catalog, configKey ed25519.PublicKey) (*pb.NodeInstallationBootstrap, string) {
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
	if len(configKey) != ed25519.PublicKeySize {
		return nil, "INSTALLATION_SIGNING_UNCONFIGURED"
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
	if !bytes.HasPrefix(nodeInstaller, []byte("#!/bin/sh\n")) {
		return nil, "INSTALLATION_SCRIPT_UNAVAILABLE"
	}
	caDigest, scriptDigest := sha256.Sum256(block.Bytes), sha256.Sum256(nodeInstaller)
	return &pb.NodeInstallationBootstrap{MasterUrl: strings.TrimSuffix(u.String(), "/"), CaSha256: hex.EncodeToString(caDigest[:]), ReleasePublicKeySha256: keySHA, InstallerSha256: hex.EncodeToString(scriptDigest[:])}, ""
}
