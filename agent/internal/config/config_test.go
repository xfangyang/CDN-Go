package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// M3-02 / U-040: configuration must be explicit before any network request or identity creation.
func TestM302StrictPrivateConfigurationAndExplicitMainIP(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.yaml")
	valid := "master_url: https://master.example.invalid:9443\nca_file: /opt/cdn-node/conf/master-ca.pem\nca_sha256: " + strings.Repeat("a", 64) + "\nmain_ip: 192.0.2.40\nroot: /opt/cdn-node\nopenresty_binary: /opt/cdn-node/openresty/nginx/sbin/nginx\n"
	if err := os.WriteFile(path, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || cfg.MainIP != "192.0.2.40" {
		t.Fatal("valid private configuration was refused", err)
	}
	for _, raw := range []string{
		strings.ReplaceAll(valid, "main_ip: 192.0.2.40\n", ""),
		strings.ReplaceAll(valid, "192.0.2.40", "127.0.0.1"),
		strings.ReplaceAll(valid, "192.0.2.40", "2001:db8::1"),
		strings.ReplaceAll(valid, "https://master.example.invalid:9443", "https://master.example.invalid:9443?token=TEST-ONLY"),
		strings.ReplaceAll(valid, "https://master.example.invalid:9443", "https://user:TEST-ONLY@master.example.invalid"),
		valid + "unknown: TEST-ONLY\n",
		valid + "---\nmain_ip: 192.0.2.41\n",
		valid + "main_ip: 192.0.2.41\n",
	} {
		if err = os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = Load(path); err == nil {
			t.Fatal("invalid configuration was accepted")
		}
	}
	if err = os.WriteFile(path, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(path); err == nil {
		t.Fatal("world-readable configuration was accepted")
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.yaml")
	if err = os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(link); err == nil {
		t.Fatal("symlink configuration was accepted")
	}
}
