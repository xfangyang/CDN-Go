package artifacts

import (
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/agentupgrade"
	"cdn-go/pkg/licenseproto"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

const MaxArtifactBytes int64 = 8 << 30

var contentRange = regexp.MustCompile(`^bytes ([0-9]+)-([0-9]+)/([0-9]+)$`)

// Download authenticates the seller's manifest before writing, resumes only a bounded private partial file,
// and publishes the destination only after hashing the complete content. / 不执行或解包下载内容。
func Download(ctx context.Context, c *client.Client, token, version, name, destination string, key ed25519.PublicKey) (err error) {
	return download(ctx, c, token, version, name, destination, key, nil)
}
func DownloadUpgrade(ctx context.Context, c *client.Client, p agentupgrade.Payload, destination string, key ed25519.PublicKey) error {
	if e := p.Validate(); e != nil {
		return e
	}
	return download(ctx, c, "", p.Version, p.Name, destination, key, &p)
}
func download(ctx context.Context, c *client.Client, token, version, name, destination string, key ed25519.PublicKey, bound *agentupgrade.Payload) (err error) {
	if !licenseproto.ValidReleaseName(version) || !licenseproto.ValidReleaseName(name) || !filepath.IsAbs(destination) || filepath.Clean(destination) != destination || len(key) != ed25519.PublicKeySize {
		return fmt.Errorf("AGENT_ARTIFACT_INVALID")
	}
	if err = state.PrivateDirectory(filepath.Dir(destination)); err != nil {
		return err
	}
	partial := destination + ".partial"
	offset := int64(0)
	if info, e := os.Lstat(partial); e == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > MaxArtifactBytes {
			return fmt.Errorf("AGENT_PARTIAL_FILE_INVALID")
		}
		offset = info.Size()
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	rangeHeader := ""
	if offset > 0 {
		rangeHeader = "bytes=" + strconv.FormatInt(offset, 10) + "-"
	}
	response, err := c.Request(ctx, http.MethodGet, "/agent/v1/artifacts/"+name, "", nil, token, rangeHeader)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	if response.StatusCode != 200 && response.StatusCode != 206 && response.StatusCode != 416 {
		raw, e := io.ReadAll(io.LimitReader(response.Body, 65536))
		if e != nil {
			return e
		}
		defer clear(raw)
		return client.HTTPFailure(response.StatusCode, raw)
	}
	manifestRaw, err := base64.RawURLEncoding.Strict().DecodeString(response.Header.Get("X-Release-Manifest"))
	if err != nil || len(manifestRaw) > 32768 {
		return fmt.Errorf("AGENT_ARTIFACT_MANIFEST_INVALID")
	}
	manifest, err := licenseproto.VerifyRelease(licenseproto.SignedRelease{Manifest: manifestRaw, Signature: response.Header.Get("X-Release-Signature")}, key)
	if err != nil || manifest.Version != version {
		return fmt.Errorf("AGENT_ARTIFACT_SIGNATURE_INVALID")
	}
	var expected *licenseproto.ReleaseFile
	for _, f := range manifest.Files {
		if f.Name == name {
			copy := f
			expected = &copy
			break
		}
	}
	if expected == nil || expected.Size > MaxArtifactBytes {
		return fmt.Errorf("AGENT_ARTIFACT_NOT_LISTED")
	}
	if bound != nil {
		canonical, e := manifest.Canonical()
		if e != nil {
			return e
		}
		sum := sha256.Sum256(canonical)
		if hex.EncodeToString(sum[:]) != bound.ManifestSHA256 || manifest.MinimumUpgradeVersion != bound.Minimum || expected.SHA256 != bound.SHA256 || expected.Size != bound.Size {
			return fmt.Errorf("AGENT_UPGRADE_MANIFEST_CHANGED")
		}
	}
	if response.StatusCode == 206 {
		match := contentRange.FindStringSubmatch(response.Header.Get("Content-Range"))
		if len(match) != 4 {
			return fmt.Errorf("AGENT_ARTIFACT_RANGE_INVALID")
		}
		start, e1 := strconv.ParseInt(match[1], 10, 64)
		end, e2 := strconv.ParseInt(match[2], 10, 64)
		total, e3 := strconv.ParseInt(match[3], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil || start != offset || end != expected.Size-1 || total != expected.Size {
			return fmt.Errorf("AGENT_ARTIFACT_RANGE_INVALID")
		}
	} else if response.StatusCode == 200 {
		offset = 0
	} else if offset != expected.Size {
		return fmt.Errorf("AGENT_ARTIFACT_RANGE_INVALID")
	}
	if offset > expected.Size {
		return fmt.Errorf("AGENT_PARTIAL_FILE_INVALID")
	}
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			err = errors.Join(err, f.Close())
		}
	}()
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || actual.Mode().Perm() != 0600 {
		return fmt.Errorf("AGENT_PARTIAL_FILE_INVALID")
	}
	if offset == 0 {
		if err = f.Truncate(0); err != nil {
			return err
		}
	} else if actual.Size() != offset {
		return fmt.Errorf("AGENT_PARTIAL_FILE_CHANGED")
	}
	if _, err = f.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	if response.StatusCode != 416 {
		n, e := io.Copy(f, io.LimitReader(response.Body, expected.Size-offset+1))
		if e != nil {
			return e
		}
		if n != expected.Size-offset {
			if n > expected.Size-offset {
				closeErr := f.Close()
				closed = true
				return errors.Join(fmt.Errorf("AGENT_ARTIFACT_SIZE_MISMATCH"), closeErr, os.Remove(partial))
			}
			return fmt.Errorf("AGENT_ARTIFACT_SIZE_MISMATCH")
		}
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected.SHA256 {
		closeErr := f.Close()
		closed = true
		removeErr := os.Remove(partial)
		return errors.Join(fmt.Errorf("AGENT_ARTIFACT_DIGEST_MISMATCH"), closeErr, removeErr)
	}
	if err = f.Sync(); err != nil {
		return err
	}
	err = f.Close()
	closed = true
	if err != nil {
		return err
	}
	if info, e := os.Lstat(destination); e == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("AGENT_ARTIFACT_DESTINATION_INVALID")
	} else if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if err = os.Rename(partial, destination); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(destination))
	if err != nil {
		return err
	}
	if err = errors.Join(dir.Sync(), dir.Close()); err != nil {
		return err
	}
	return ownership.Record(destination, false, true)
}
