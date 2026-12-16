//go:build integration && s8_testenv

package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cdn-go/pkg/esx"

	"github.com/stretchr/testify/require"
)

// TestS8PrepareES starts a TEST ONLY single-node Elasticsearch with TLS and the
// master's least-privilege role, and writes the master environment lines to
// $CDN_S8_STATE/es.env (root-only). The node address must be reachable by nodes.
func TestS8PrepareES(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Minute)
	defer cancel()
	state := filepath.Clean(s8Env(t, "CDN_S8_STATE", ""))
	source := filepath.Clean(s8Env(t, "CDN_S8_SOURCE_ROOT", ""))
	address := s8Env(t, "CDN_S8_ES_ADDRESS", "")
	ip := net.ParseIP(address)
	require.NotNil(t, ip, "CDN_S8_ES_ADDRESS must be an IP address")
	_, err := os.Lstat(filepath.Join(state, "es.env"))
	require.ErrorIs(t, err, os.ErrNotExist, "an S8 Elasticsearch already exists here")

	raw, err := os.ReadFile(filepath.Join(source, "deploy/dev/es-probe/images.lock.json"))
	require.NoError(t, err)
	var lock struct {
		Version       string            `json:"version"`
		Elasticsearch map[string]string `json:"elasticsearch"`
	}
	require.NoError(t, json.Unmarshal(raw, &lock))
	image := lock.Elasticsearch["repository"] + "@" + lock.Elasticsearch["amd64"]
	require.Equal(t, "9.5.4", lock.Version)
	require.Contains(t, image, "@sha256:")
	_, err = output(ctx, "docker", "pull", "--platform", "linux/amd64", image)
	require.NoError(t, err, "pull the locked Elasticsearch image")

	ca, cert, key := s8ESTLS(t, ip)
	defer clear(key)
	caFile := filepath.Join(state, "es-ca.pem")
	require.NoError(t, os.WriteFile(caFile, ca, 0600))
	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM(ca))

	password := s8Random(t, 24)
	masterPassword := s8Random(t, 24)
	name := "cdn-s8-es"
	args := []string{"create", "--name", name, "--restart", "unless-stopped", "--memory", "3g", "-p", address + ":9200:9200", "-p", "127.0.0.1:9200:9200", "-v", "cdn-s8-es:/usr/share/elasticsearch/data"}
	for _, value := range []string{
		"discovery.type=single-node", "node.name=es", "node.store.allow_mmap=false", "transport.host=127.0.0.1",
		"ELASTIC_PASSWORD=" + password, "ES_JAVA_OPTS=-Xms1g -Xmx1g", "xpack.security.enabled=true", "xpack.security.autoconfiguration.enabled=false",
		"xpack.security.http.ssl.enabled=true", "xpack.security.http.ssl.key=es.key", "xpack.security.http.ssl.certificate=es.crt", "xpack.security.http.ssl.certificate_authorities=es-ca.crt",
		"xpack.security.transport.ssl.enabled=true", "xpack.security.transport.ssl.verification_mode=full", "xpack.security.transport.ssl.key=es.key", "xpack.security.transport.ssl.certificate=es.crt", "xpack.security.transport.ssl.certificate_authorities=es-ca.crt",
	} {
		args = append(args, "-e", value)
	}
	_, err = output(ctx, "docker", append(args, image)...)
	require.NoError(t, err, "create Elasticsearch container")
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	for file, content := range map[string][]byte{"es-ca.crt": ca, "es.crt": cert, "es.key": key} {
		require.NoError(t, writer.WriteHeader(&tar.Header{Name: file, Mode: 0600, Size: int64(len(content)), Uid: 1000, Gid: 0}))
		_, err = writer.Write(content)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	copyCommand := exec.CommandContext(ctx, "docker", "cp", "-a", "-", name+":/usr/share/elasticsearch/config/")
	copyCommand.Stdin = &archive
	require.NoError(t, copyCommand.Run(), "copy TLS material into the container")
	_, err = output(ctx, "docker", "start", name)
	require.NoError(t, err)

	endpoint := "https://" + net.JoinHostPort(address, "9200")
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Timeout: 90 * time.Second, Transport: transport}
	require.NoError(t, waitFor(ctx, 5*time.Minute, func() error {
		var info struct {
			Version struct {
				Number string `json:"number"`
			} `json:"version"`
		}
		if e := browserESRequest(ctx, client, endpoint, password, http.MethodGet, "/", nil, &info); e != nil {
			return e
		}
		if info.Version.Number != lock.Version {
			return errors.New("Elasticsearch version mismatch")
		}
		return nil
	}))
	role := map[string]any{"cluster": []string{"monitor", "manage_index_templates", "manage_ilm", "manage_own_api_key"}, "indices": []map[string]any{{"names": []string{"cdn-*"}, "privileges": []string{"manage", "read", "write", "view_index_metadata"}}, {"names": []string{".ds-cdn-monitor-result-*"}, "privileges": []string{"index", "read", "view_index_metadata"}, "allow_restricted_indices": false}}}
	require.NoError(t, browserESRequest(ctx, client, endpoint, password, http.MethodPut, "/_security/role/cdn_master", role, nil))
	require.NoError(t, browserESRequest(ctx, client, endpoint, password, http.MethodPost, "/_security/user/cdn_master", map[string]any{"password": masterPassword, "roles": []string{"cdn_master"}, "full_name": "TEST ONLY S8 master"}, nil))
	projection, err := esx.New(esx.Config{URL: endpoint, CAFile: caFile, Username: "cdn_master", Password: masterPassword})
	require.NoError(t, err)
	defer projection.Close()
	require.NoError(t, projection.Ensure(ctx), "initialize telemetry streams")

	env := strings.Join([]string{"CDN_MASTER_ES_URL=" + endpoint, "CDN_MASTER_ES_CA_FILE=" + caFile, "CDN_MASTER_ES_USERNAME=cdn_master", "CDN_MASTER_ES_PASSWORD=" + masterPassword}, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(state, "es.env"), []byte(env), 0600))
	t.Log("S8 Elasticsearch ready; append es.env to the master environment files and restart the master services")
}

func s8ESTLS(t *testing.T, ip net.IP) (caPEM, certPEM, keyPEM []byte) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	now := time.Now()
	serial := func() *big.Int {
		value, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
		require.NoError(t, e)
		return value
	}
	ca := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "TEST ONLY S8 Elasticsearch CA"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(366 * 24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	require.NoError(t, err)
	ca, err = x509.ParseCertificate(caDER)
	require.NoError(t, err)
	leaf := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "es"}, DNSNames: []string{"es", "localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), ip}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(365 * 24 * time.Hour), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, caKey)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	defer clear(der)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}
