// Package acmetoken stores HTTP-01 challenge responses for OpenResty.
// The master queues ACME_HTTP_TOKEN to every node of the site, and again to
// revoke the token once the order is validated (§13, R-CERT-03).
package acmetoken

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Type matches the master's node task type.
const Type = "ACME_HTTP_TOKEN"

// MaxAge bounds a token left behind by a lost revoke task.
const MaxAge = 2 * time.Hour

// Payload is the master's ACME HTTP token payload.
type Payload struct {
	Token            string `json:"token"`
	KeyAuthorization string `json:"key_authorization,omitempty"`
	Remove           bool   `json:"remove,omitempty"`
}

// ErrInvalid marks a payload the agent will not act on.
var ErrInvalid = errors.New("ACME_TOKEN_INVALID")

var (
	tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,256}$`)
	thumbPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
)

// Decode parses a payload. The token is an RFC 8555 base64url value, and the
// key authorization must be "<token>.<thumbprint>".
func Decode(raw []byte) (Payload, error) {
	var p Payload
	if err := json.Unmarshal(raw, &p); err != nil || !tokenPattern.MatchString(p.Token) {
		return Payload{}, ErrInvalid
	}
	if p.Remove {
		if p.KeyAuthorization != "" {
			return Payload{}, ErrInvalid
		}
		return p, nil
	}
	prefix := p.Token + "."
	if len(p.KeyAuthorization) <= len(prefix) || p.KeyAuthorization[:len(prefix)] != prefix ||
		!thumbPattern.MatchString(p.KeyAuthorization[len(prefix):]) {
		return Payload{}, ErrInvalid
	}
	return p, nil
}

// Apply writes or removes the token file atomically, then drops tokens older
// than MaxAge. Both effects are idempotent, so a re-run task is harmless.
func Apply(dir string, p Payload, now time.Time) error {
	if dir == "" || !filepath.IsAbs(dir) || !tokenPattern.MatchString(p.Token) {
		return ErrInvalid
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// The Agent runs with UMask=0077; OpenResty workers (another user) must be able to enter it.
	if err := os.Chmod(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, p.Token)
	if p.Remove {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else if err := writeFile(dir, path, []byte(p.KeyAuthorization)); err != nil {
		return err
	}
	return prune(dir, now)
}

func writeFile(dir, path string, content []byte) error {
	tmp, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err = tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	// OpenResty workers run as another user and only need to read it.
	if err = tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func prune(dir string, now time.Time) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < MaxAge {
			continue
		}
		if err = os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
