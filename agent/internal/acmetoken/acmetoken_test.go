package acmetoken

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const token = "abcdefghijklmnop_0123-XYZ"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// R-CERT-03: nodes answer /.well-known/acme-challenge/ with the key authorization.
func TestRCERT03DecodeACMEToken(t *testing.T) {
	p, err := Decode([]byte(`{"token":"` + token + `","key_authorization":"` + token + `.thumbprint_0123456789"}`))
	must(t, err)
	if p.Token != token {
		t.Fatalf("token %q", p.Token)
	}
	_, err = Decode([]byte(`{"token":"` + token + `","remove":true}`))
	must(t, err)
	for _, raw := range []string{
		`{"token":"../../etc/passwd-aaaaaaaa","key_authorization":"x"}`,
		`{"token":"short","key_authorization":"short.thumbprint_0123456789"}`,
		`{"token":"` + token + `","key_authorization":"other.thumbprint_0123456789"}`,
		`{"token":"` + token + `","key_authorization":"` + token + `.bad thumb"}`,
		`{"token":"` + token + `","remove":true,"key_authorization":"` + token + `.thumbprint_0123456789"}`,
		`not json`,
	} {
		if _, err = Decode([]byte(raw)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: %v", raw, err)
		}
	}
}

func TestRCERT03ApplyACMEToken(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "acme")
	now := time.Now()
	value := token + ".thumbprint_0123456789"
	must(t, Apply(dir, Payload{Token: token, KeyAuthorization: value}, now))
	raw, err := os.ReadFile(filepath.Join(dir, token))
	must(t, err)
	if string(raw) != value {
		t.Fatalf("content %q", raw)
	}
	info, err := os.Stat(filepath.Join(dir, token))
	must(t, err)
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", info.Mode())
	}
	// Re-running either effect is harmless.
	must(t, Apply(dir, Payload{Token: token, KeyAuthorization: value}, now))
	must(t, Apply(dir, Payload{Token: token, Remove: true}, now))
	must(t, Apply(dir, Payload{Token: token, Remove: true}, now))
	if _, err = os.Stat(filepath.Join(dir, token)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("token kept: %v", err)
	}
	if err = Apply("relative", Payload{Token: token, Remove: true}, now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("relative dir: %v", err)
	}
}

func TestRCERT03PruneStaleACMEToken(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "stale_token_000000000")
	must(t, os.WriteFile(stale, []byte("x"), 0o644))
	old := time.Now().Add(-3 * time.Hour)
	must(t, os.Chtimes(stale, old, old))
	must(t, Apply(dir, Payload{Token: token, KeyAuthorization: token + ".thumbprint_0123456789"}, time.Now()))
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale kept: %v", err)
	}
	_, err := os.Stat(filepath.Join(dir, token))
	must(t, err)
}

// S8: the Agent runs with UMask=0077, but OpenResty workers must enter the token directory.
func TestS8TokenDirectoryStaysWorkerReadableUnderUmask077(t *testing.T) {
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	dir := filepath.Join(t.TempDir(), "acme")
	name := strings.Repeat("a", 24)
	must(t, Apply(dir, Payload{Token: name, KeyAuthorization: name + "." + strings.Repeat("b", 43)}, time.Now()))
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("directory %v %v", info, err)
	}
}
