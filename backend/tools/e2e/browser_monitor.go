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
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"cdn-go/pkg/esx"
)

func (f *fixture) prepareBrowserES(ctx context.Context) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(f.root, "deploy/dev/es-probe/images.lock.json"))
	if err != nil {
		return nil, err
	}
	var lock struct {
		Version       string            `json:"version"`
		Elasticsearch map[string]string `json:"elasticsearch"`
	}
	if err = json.Unmarshal(raw, &lock); err != nil {
		return nil, err
	}
	image := lock.Elasticsearch["repository"] + "@" + lock.Elasticsearch[runtime.GOARCH]
	if lock.Version != "9.5.4" || !strings.Contains(image, "@sha256:") || len(lock.Elasticsearch[runtime.GOARCH]) != 71 {
		return nil, errors.New("locked browser Elasticsearch image is invalid")
	}
	metadata, err := output(ctx, "docker", "image", "inspect", "--format", "{{.Architecture}}\n{{range .RepoDigests}}{{println .}}{{end}}", image)
	if err != nil || !strings.HasPrefix(metadata, runtime.GOARCH+"\n") || !strings.Contains(metadata, "\n"+image) {
		// Match the other clean-machine Docker dependencies: pull only the already locked digest.
		if _, err = output(ctx, "docker", "pull", "--platform", "linux/"+runtime.GOARCH, image); err != nil {
			return nil, errors.New("locked browser Elasticsearch image could not be prepared")
		}
		metadata, err = output(ctx, "docker", "image", "inspect", "--format", "{{.Architecture}}\n{{range .RepoDigests}}{{println .}}{{end}}", image)
		if err != nil || !strings.HasPrefix(metadata, runtime.GOARCH+"\n") || !strings.Contains(metadata, "\n"+image) {
			return nil, errors.New("locked browser Elasticsearch image architecture/digest mismatch")
		}
	}
	ca, cert, key, roots, err := browserESTLS()
	if err != nil {
		return nil, err
	}
	defer clear(key)
	caFile := filepath.Join(f.temp, "browser-es-ca.pem")
	if err = os.WriteFile(caFile, ca, 0600); err != nil {
		return nil, err
	}
	name := "cdn-go-e2e-" + f.runID + "-browser-es"
	f.containers = append(f.containers, name)
	if err = f.refreshBrowserOwner(); err != nil {
		return nil, err
	}
	password := "FAKE_BROWSER_ES_ADMIN_" + f.runID
	args := []string{"create", "--name", name, "--label", "cdn-go.e2e.run=" + f.runID, "--memory", "3g", "-p", "127.0.0.1::9200"}
	for _, value := range []string{
		"discovery.type=single-node", "node.name=es", "node.store.allow_mmap=false", "transport.host=127.0.0.1",
		"ELASTIC_PASSWORD=" + password, "ES_JAVA_OPTS=-Xms1g -Xmx1g", "xpack.security.enabled=true", "xpack.security.autoconfiguration.enabled=false",
		"xpack.security.http.ssl.enabled=true", "xpack.security.http.ssl.key=browser-es.key", "xpack.security.http.ssl.certificate=browser-es.crt", "xpack.security.http.ssl.certificate_authorities=browser-es-ca.crt",
		"xpack.security.transport.ssl.enabled=true", "xpack.security.transport.ssl.verification_mode=full", "xpack.security.transport.ssl.key=browser-es.key", "xpack.security.transport.ssl.certificate=browser-es.crt", "xpack.security.transport.ssl.certificate_authorities=browser-es-ca.crt",
	} {
		args = append(args, "-e", value)
	}
	args = append(args, image)
	if _, err = output(ctx, "docker", args...); err != nil {
		return nil, errors.New("create isolated browser Elasticsearch failed")
	}
	// Private keys are copied as UID 1000/mode 0600 directly into this owned container.
	// No host-readable key mount, historical volume, or host-global ES configuration is used.
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	for name, content := range map[string][]byte{"browser-es-ca.crt": ca, "browser-es.crt": cert, "browser-es.key": key} {
		if err = writer.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(content)), Uid: 1000, Gid: 0}); err != nil {
			return nil, err
		}
		if _, err = writer.Write(content); err != nil {
			return nil, err
		}
	}
	if err = writer.Close(); err != nil {
		return nil, err
	}
	copy := exec.CommandContext(ctx, "docker", "cp", "-a", "-", name+":/usr/share/elasticsearch/config/")
	copy.Stdin = &archive
	if err = copy.Run(); err != nil {
		return nil, errors.New("copy isolated browser Elasticsearch TLS material failed")
	}
	if _, err = output(ctx, "docker", "start", name); err != nil {
		return nil, err
	}
	address, err := publishedAddress(ctx, name, "9200")
	if err != nil {
		return nil, err
	}
	endpoint := "https://" + address
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Timeout: 5 * time.Second, Transport: transport}
	if err = waitFor(ctx, 120*time.Second, func() error {
		var info struct {
			Version struct {
				Number string `json:"number"`
			} `json:"version"`
		}
		if err := browserESRequest(ctx, client, endpoint, password, http.MethodGet, "/", nil, &info); err != nil {
			return err
		}
		if info.Version.Number != lock.Version {
			return errors.New("browser Elasticsearch version mismatch")
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("isolated browser Elasticsearch readiness: %w", err)
	}
	role := map[string]any{"cluster": []string{"monitor", "manage_index_templates", "manage_ilm"}, "indices": []map[string]any{{"names": []string{"cdn-*"}, "privileges": []string{"manage", "read", "write", "view_index_metadata"}}, {"names": []string{".ds-cdn-monitor-result-*"}, "privileges": []string{"index", "read", "view_index_metadata"}, "allow_restricted_indices": false}}}
	if err = browserESRequest(ctx, client, endpoint, password, http.MethodPut, "/_security/role/browser_master", role, nil); err != nil {
		return nil, err
	}
	masterPassword := "FAKE_BROWSER_ES_MASTER_" + f.runID
	if err = browserESRequest(ctx, client, endpoint, password, http.MethodPost, "/_security/user/browser_master", map[string]any{"password": masterPassword, "roles": []string{"browser_master"}, "full_name": "TEST ONLY isolated browser monitor"}, nil); err != nil {
		return nil, err
	}
	projection, err := esx.New(esx.Config{URL: endpoint, CAFile: caFile, Username: "browser_master", Password: masterPassword})
	if err != nil {
		return nil, err
	}
	defer projection.Close()
	// The historical M3-11 helper consumed already provisioned M3-06 streams. A fresh
	// gate owns that prerequisite too; never let ES auto-create ordinary indices first.
	if err = ensureBrowserTelemetry(ctx, projection.Ensure, func() error {
		return privateBrowserJSON(filepath.Join(f.temp, "es.json"), map[string]string{"URL": endpoint, "Username": "browser_master", "ca_file": caFile, "master_password": masterPassword})
	}); err != nil {
		return nil, err
	}
	fmt.Printf("E2E: isolated TLS Elasticsearch %s ready (%s)\n", lock.Version, f.runID)
	return []string{"CDN_MASTER_ES_URL=" + endpoint, "CDN_MASTER_ES_CA_FILE=" + caFile, "CDN_MASTER_ES_USERNAME=browser_master", "CDN_MASTER_ES_PASSWORD=" + masterPassword}, nil
}

// Publishing the producer's connection manifest is the readiness boundary: an
// uninitialized/failed ES must never become available to the old business producer.
func ensureBrowserTelemetry(ctx context.Context, ensure func(context.Context) error, publish func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ensure(ctx); err != nil {
		return fmt.Errorf("initialize fresh browser telemetry streams: %w", err)
	}
	return publish()
}

func browserESRequest(ctx context.Context, client *http.Client, endpoint, password, method, path string, value, result any) error {
	var body io.Reader
	if value != nil {
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint+path, body)
	if err != nil {
		return err
	}
	request.SetBasicAuth("elastic", password)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return errors.New("browser Elasticsearch TLS request failed")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("browser Elasticsearch HTTP %d", response.StatusCode)
	}
	if result != nil {
		return json.NewDecoder(io.LimitReader(response.Body, 1024*1024)).Decode(result)
	}
	return nil
}

func browserESTLS() (caPEM, leafPEM, keyPEM []byte, roots *x509.CertPool, err error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY fresh browser ES CA"}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(4 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	ca, err = x509.ParseCertificate(caDER)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "TEST ONLY fresh browser ES"}, DNSNames: []string{"es", "localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(3 * time.Hour), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	defer clear(der)
	caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	roots = x509.NewCertPool()
	roots.AppendCertsFromPEM(caPEM)
	return caPEM, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), roots, nil
}
