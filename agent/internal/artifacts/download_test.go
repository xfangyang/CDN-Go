package artifacts

import (
	"bytes"
	"cdn-go/agent/internal/client"
	"cdn-go/pkg/licenseproto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestM302ArtifactsSignedRangeResumeAndTamper(t *testing.T) {
	data := bytes.Repeat([]byte("TEST ONLY inert artifact\n"), 1000)
	hash := sha256.Sum256(data)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manifest := licenseproto.ReleaseManifest{Schema: "v1", Version: "0.0.0-test-only", Channel: "trial", PublishedAt: "2026-10-21T00:00:00Z", MinimumUpgradeVersion: "0.0.0", Files: []licenseproto.ReleaseFile{{Name: "TEST-ONLY-agent.bin", SHA256: hex.EncodeToString(hash[:]), Size: int64(len(data))}}}
	signed, err := licenseproto.SignRelease(manifest, private)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := false
	oversized := false
	badSignature := false
	seenRange := ""
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		seenRange = r.Header.Get("Range")
		if r.Header.Get("Authorization") != "Bearer "+strings.Repeat("A", 43) {
			t.Error("install token did not use the authorization header")
		}
		if r.URL.RawQuery != "" {
			t.Error("token leaked to URL")
		}
		w.Header().Set("X-Release-Manifest", base64.RawURLEncoding.EncodeToString(signed.Manifest))
		signature := signed.Signature
		if badSignature {
			signature = strings.Repeat("A", 86)
		}
		w.Header().Set("X-Release-Signature", signature)
		content := bytes.Clone(data)
		if corrupt {
			content[len(content)-1] ^= 1
		}
		if oversized {
			content = append(content, 'X')
		}
		http.ServeContent(w, r, "TEST-ONLY-agent.bin", time.Time{}, bytes.NewReader(content))
	}))
	defer server.Close()
	c := &client.Client{HTTP: server.Client(), BaseURL: server.URL, Now: time.Now}
	token := strings.Repeat("A", 43)
	directory := filepath.Join(t.TempDir(), "artifacts")
	if err = os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(directory, "verified.bin")
	if err = os.WriteFile(target+".partial", data[:17], 0600); err != nil {
		t.Fatal(err)
	}
	if err = Download(t.Context(), c, token, manifest.Version, "TEST-ONLY-agent.bin", target, public); err != nil {
		t.Fatal(err)
	}
	if seenRange != "bytes=17-" {
		t.Fatal("did not resume at the retained offset")
	}
	actual, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, data) {
		t.Fatal("verified bytes differ")
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("download permissions are not private")
	}
	// A complete partial file receives 416 and is published only after checking its complete hash.
	complete := filepath.Join(directory, "complete.bin")
	if err = os.WriteFile(complete+".partial", data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = Download(t.Context(), c, token, manifest.Version, "TEST-ONLY-agent.bin", complete, public); err != nil {
		t.Fatal(err)
	}
	corrupt = true
	bad := filepath.Join(directory, "corrupt.bin")
	if err = Download(t.Context(), c, token, manifest.Version, "TEST-ONLY-agent.bin", bad, public); err == nil {
		t.Fatal("damaged artifact was accepted")
	}
	if _, err = os.Lstat(bad); !os.IsNotExist(err) {
		t.Fatal("damaged artifact became visible")
	}
	if _, err = os.Lstat(bad + ".partial"); !os.IsNotExist(err) {
		t.Fatal("corrupt partial file prevents a clean retry")
	}
	corrupt = false
	oversized = true
	if err = Download(t.Context(), c, token, manifest.Version, "TEST-ONLY-agent.bin", bad, public); err == nil {
		t.Fatal("oversized artifact was accepted")
	}
	if _, err = os.Lstat(bad + ".partial"); !os.IsNotExist(err) {
		t.Fatal("oversized partial file prevents a clean retry")
	}
	oversized = false
	badSignature = true
	if err = Download(t.Context(), c, token, manifest.Version, "TEST-ONLY-agent.bin", bad, public); err == nil {
		t.Fatal("bad signature was accepted")
	}
	badSignature = false
	if err = Download(t.Context(), c, token, "other-version", "TEST-ONLY-agent.bin", bad, public); err == nil {
		t.Fatal("cross-version artifact was accepted")
	}
	before := requests
	if err = Download(t.Context(), c, token, manifest.Version, "../credential", bad, public); err == nil {
		t.Fatal("traversal was accepted")
	}
	if requests != before {
		t.Fatal("invalid name reached the server")
	}
}
