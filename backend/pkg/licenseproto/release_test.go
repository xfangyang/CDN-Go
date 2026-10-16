package licenseproto

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// M1-07: independent fixed release vector, recursive canonicalization and purpose separation.
func TestM107ReleaseVectorAndTampering(t *testing.T) {
	raw, err := os.ReadFile("testdata/release-vectors.json")
	require.NoError(t, err)
	var vector struct {
		SeedLabel            string `json:"seed_label"`
		PublicKeyHex         string `json:"public_key_hex"`
		Manifest             ReleaseManifest
		Canonical, Signature string
	}
	require.NoError(t, json.Unmarshal(raw, &vector))
	seed := sha256.Sum256([]byte(vector.SeedLabel))
	key := ed25519.NewKeyFromSeed(seed[:])
	pub := key.Public().(ed25519.PublicKey)
	require.Equal(t, vector.PublicKeyHex, hex.EncodeToString(pub))
	signed, err := SignRelease(vector.Manifest, key)
	require.NoError(t, err)
	require.Equal(t, vector.Canonical, string(signed.Manifest))
	require.Equal(t, vector.Signature, signed.Signature)
	_, err = VerifyRelease(signed, pub)
	require.NoError(t, err)
	for _, mutate := range []func(*ReleaseManifest){func(m *ReleaseManifest) { m.Version = "0.0.1" }, func(m *ReleaseManifest) { m.Channel = "stable" }, func(m *ReleaseManifest) { m.Files[0].Size++ }, func(m *ReleaseManifest) { m.Files[0].SHA256 = strings.Repeat("a", 64) }, func(m *ReleaseManifest) { m.PublishedAt = "2026-10-17T00:00:00Z" }, func(m *ReleaseManifest) { m.MinimumUpgradeVersion = "0.0.1" }} {
		m, err := DecodeRelease(signed.Manifest)
		require.NoError(t, err)
		mutate(&m)
		changed, err := m.Canonical()
		require.NoError(t, err)
		_, err = VerifyRelease(SignedRelease{changed, signed.Signature}, pub)
		require.ErrorIs(t, err, ErrSignature)
	}
	wrong := sha256.Sum256([]byte("TEST ONLY different grant signing key"))
	_, err = VerifyRelease(signed, ed25519.NewKeyFromSeed(wrong[:]).Public().(ed25519.PublicKey))
	require.ErrorIs(t, err, ErrSignature)
	// Even using the same mathematical key cannot substitute a grant-purpose signature.
	grantSig := ed25519.Sign(key, append([]byte(GrantPurpose), signed.Manifest...))
	bad := signed
	bad.Signature = base64.RawURLEncoding.EncodeToString(grantSig)
	_, err = VerifyRelease(bad, pub)
	require.ErrorIs(t, err, ErrSignature)
	_, err = VerifyGrant(SignedGrant{Grant: signed.Manifest, Signature: signed.Signature}, pub)
	require.Error(t, err)
	for _, body := range []string{strings.Replace(vector.Canonical, `"schema":"v1"`, `"schema":"v1","schema":"v1"`, 1), strings.Replace(vector.Canonical, `"size":`, `"size":0e`, 1), strings.Replace(vector.Canonical, `"name":"install-master.sh"`, `"name":"../install-master.sh"`, 1), strings.Replace(vector.Canonical, `"files":[`, `"unknown":1,"files":[`, 1)} {
		_, err := DecodeRelease([]byte(body))
		require.Error(t, err)
	}
	_, err = SignRelease(vector.Manifest, key[:20])
	require.ErrorIs(t, err, ErrKey)
	_, err = VerifyRelease(signed, pub[:20])
	require.ErrorIs(t, err, ErrKey)
	envelope, err := json.Marshal(signed)
	require.NoError(t, err)
	_, err = DecodeSignedRelease(envelope)
	require.NoError(t, err)
	_, err = DecodeSignedRelease([]byte(`{"manifest":{},"signature":"a","signature":"b"}`))
	require.Error(t, err)
}
