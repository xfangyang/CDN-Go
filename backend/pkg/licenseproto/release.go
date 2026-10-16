package licenseproto

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"sort"
	"time"
)

const ReleasePurpose = "cdn-go-release-manifest-v1\n"
const InstallerName = "install-master.sh"

var releaseNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,127}$`)

// ReleaseManifest 是独立于授权凭据的发行协议。 / A release never grants a license.
type ReleaseManifest struct {
	Schema                string        `json:"schema"`
	Version               string        `json:"version"`
	Channel               string        `json:"channel"`
	PublishedAt           string        `json:"published_at"`
	MinimumUpgradeVersion string        `json:"minimum_upgrade_version"`
	Files                 []ReleaseFile `json:"files"`
}
type ReleaseFile struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}
type SignedRelease struct {
	Manifest  json.RawMessage `json:"manifest"`
	Signature string          `json:"signature"`
}

func ReleaseKeyID(key ed25519.PublicKey) string {
	h := sha256.Sum256(key)
	return hex.EncodeToString(h[:])
}
func ValidReleaseName(name string) bool { return releaseNamePattern.MatchString(name) }
func (m ReleaseManifest) Validate() error {
	if m.Schema != "v1" || !ValidReleaseName(m.Version) || !ValidReleaseName(m.MinimumUpgradeVersion) || (m.Channel != "stable" && m.Channel != "trial") || len(m.Files) < 1 || len(m.Files) > 32 {
		return ErrInvalid
	}
	t, err := time.Parse(time.RFC3339, m.PublishedAt)
	if err != nil || t.UTC().Format(time.RFC3339) != m.PublishedAt {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, f := range m.Files {
		if !ValidReleaseName(f.Name) || seen[f.Name] || f.Size <= 0 || !hashPattern.MatchString(f.SHA256) {
			return ErrInvalid
		}
		seen[f.Name] = true
	}
	return nil
}
func (m ReleaseManifest) Canonical() ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	// Sort every object recursively; array order is signed and preserved. / 数组顺序也是签名的一部分。
	raw, err := json.Marshal(m)
	if err != nil || len(raw) > MaxDocumentBytes {
		return nil, ErrInvalid
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err = decoder.Decode(&value); err != nil {
		return nil, ErrInvalid
	}
	var out bytes.Buffer
	var encode func(any) error
	encode = func(v any) error {
		switch v := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(v))
			for k := range v {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			out.WriteByte('{')
			for i, k := range keys {
				if i > 0 {
					out.WriteByte(',')
				}
				key, _ := json.Marshal(k)
				out.Write(key)
				out.WriteByte(':')
				if err := encode(v[k]); err != nil {
					return err
				}
			}
			out.WriteByte('}')
		case []any:
			out.WriteByte('[')
			for i, item := range v {
				if i > 0 {
					out.WriteByte(',')
				}
				if err := encode(item); err != nil {
					return err
				}
			}
			out.WriteByte(']')
		default:
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			out.Write(b)
		}
		return nil
	}
	if err = encode(value); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func DecodeRelease(raw []byte) (ReleaseManifest, error) {
	if _, err := strictObject(raw, []string{"schema", "version", "channel", "published_at", "minimum_upgrade_version", "files"}); err != nil {
		return ReleaseManifest{}, err
	}
	var m ReleaseManifest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return m, ErrInvalid
	}
	return m, m.Validate()
}
func DecodeSignedRelease(raw []byte) (SignedRelease, error) {
	if _, err := strictObject(raw, []string{"manifest", "signature"}); err != nil {
		return SignedRelease{}, err
	}
	var s SignedRelease
	if json.Unmarshal(raw, &s) != nil {
		return s, ErrInvalid
	}
	_, err := DecodeRelease(s.Manifest)
	return s, err
}
func SignRelease(m ReleaseManifest, key ed25519.PrivateKey) (SignedRelease, error) {
	if len(key) != ed25519.PrivateKeySize {
		return SignedRelease{}, ErrKey
	}
	derived := ed25519.NewKeyFromSeed(key[:ed25519.SeedSize])
	defer clear(derived)
	if subtle.ConstantTimeCompare(derived, key) != 1 {
		return SignedRelease{}, ErrKey
	}
	raw, err := m.Canonical()
	if err != nil {
		return SignedRelease{}, err
	}
	return SignedRelease{Manifest: raw, Signature: base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, append([]byte(ReleasePurpose), raw...)))}, nil
}
func VerifyRelease(s SignedRelease, key ed25519.PublicKey) (ReleaseManifest, error) {
	if len(key) != ed25519.PublicKeySize {
		return ReleaseManifest{}, ErrKey
	}
	m, err := DecodeRelease(s.Manifest)
	if err != nil {
		return m, err
	}
	raw, err := m.Canonical()
	if err != nil {
		return m, err
	}
	sig, err := base64.RawURLEncoding.Strict().DecodeString(s.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize || base64.RawURLEncoding.EncodeToString(sig) != s.Signature || !ed25519.Verify(key, append([]byte(ReleasePurpose), raw...), sig) {
		return ReleaseManifest{}, ErrSignature
	}
	return m, nil
}
