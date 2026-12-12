package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"os"
	"testing"

	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/nodeartifacts"
	"github.com/stretchr/testify/require"
)

// M3-10/U-038: technical bootstrap readiness must prove the actual trust chain,
// explicit public address, catalogue verification key and embedded installer.
func TestM310InstallationReadinessTrustAndDeployment(t *testing.T) {
	for _, kind := range []string{"ready", "unconfigured", "http", "userinfo", "path", "query", "empty-query", "empty-port", "wildcard", "unknown-san", "missing-key", "wrong-ca", "public-ca", "changed-release-key", "config-signing", "development-http"} {
		t.Run(kind, func(t *testing.T) {
			_, material, settings := m208ServerContext(t)
			fixture, err := testnodeartifacts.Create(t.TempDir())
			require.NoError(t, err)
			catalog, err := nodeartifacts.Load(fixture.ConfigFile, fixture.Public)
			require.NoError(t, err)
			key, _, err := ed25519.GenerateKey(rand.Reader)
			require.NoError(t, err)
			endpoint := "https://admin.cdn.test:18443/"
			expected := "INSTALLATION_TRUST_INVALID"
			switch kind {
			case "unconfigured":
				endpoint, expected = "", "INSTALLATION_COMMUNICATION_UNCONFIGURED"
			case "http", "userinfo", "path", "query", "empty-query", "empty-port", "wildcard":
				endpoint = map[string]string{"http": "http://admin.cdn.test:18443", "userinfo": "https://user@admin.cdn.test:18443", "path": "https://admin.cdn.test/portal", "query": "https://admin.cdn.test/?q=1", "empty-query": "https://admin.cdn.test:18443/?", "empty-port": "https://admin.cdn.test:", "wildcard": "https://0.0.0.0:18443"}[kind]
				expected = "INSTALLATION_COMMUNICATION_INVALID"
			case "unknown-san":
				endpoint = "https://unknown.cdn.test:18443"
			case "missing-key":
				settings.Communication.KeyFile += ".missing"
			case "wrong-ca":
				settings.Communication.CaFile = material.CertFile
			case "public-ca":
				require.NoError(t, os.Chmod(material.CAFile, 0644))
			case "changed-release-key":
				other, e := testnodeartifacts.Create(t.TempDir())
				require.NoError(t, e)
				fixture.KeyFile, expected = other.KeyFile, "INSTALLATION_RELEASE_KEY_INVALID"
			case "config-signing":
				key, expected = nil, "INSTALLATION_SIGNING_UNCONFIGURED"
			case "development-http":
				settings.Communication.InsecureDevelopmentHttp = true
				expected = "INSTALLATION_TLS_REQUIRED"
			}
			facts, reason := NodeInstallationReadiness(settings.Communication, endpoint, fixture.KeyFile, catalog, key)
			if kind == "ready" || kind == "development-http" && !allowDevelopmentCommunicationHTTP {
				require.Empty(t, reason)
				require.NotNil(t, facts)
				require.Equal(t, "https://admin.cdn.test:18443", facts.MasterUrl)
				require.Equal(t, catalog.VerificationKeySHA256(), facts.ReleasePublicKeySha256)
				raw, e := os.ReadFile(material.CAFile)
				require.NoError(t, e)
				block, _ := pem.Decode(raw)
				caSHA, scriptSHA := sha256.Sum256(block.Bytes), sha256.Sum256(nodeInstaller)
				require.Equal(t, hex.EncodeToString(caSHA[:]), facts.CaSha256)
				require.Equal(t, hex.EncodeToString(scriptSHA[:]), facts.InstallerSha256)
			} else {
				require.Nil(t, facts)
				require.Equal(t, expected, reason)
			}
		})
	}
}
