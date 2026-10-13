package licenseproto

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

type vectors struct {
	SeedLabel          string          `json:"seed_label"`
	PublicKeyHex       string          `json:"public_key_hex"`
	Grant              json.RawMessage `json:"grant"`
	Canonical          string          `json:"canonical"`
	SigningInput       string          `json:"signing_input"`
	SigningInputSHA256 string          `json:"signing_input_sha256"`
	Signature          string          `json:"signature"`
	Request            struct {
		CredentialLabel                                             string `json:"credential_label"`
		Method, Path, Deployment, Timestamp, Nonce, Body, Signature string
		BodySHA256                                                  string `json:"body_sha256"`
		SigningInput                                                string `json:"signing_input"`
	} `json:"request"`
	Machine struct {
		MachineID    string `json:"machine_id"`
		ProductUUID  string `json:"product_uuid"`
		Code         string `json:"code"`
		StoredHash   string `json:"stored_hash"`
		FallbackCode string `json:"fallback_code"`
	} `json:"machine"`
}

func loadVectors(t testing.TB) vectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/v1-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err = json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func testGrant(t testing.TB) Grant {
	t.Helper()
	g, err := DecodeGrant(loadVectors(t).Grant)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestM102IndependentGrantVector(t *testing.T) {
	v := loadVectors(t)
	g := testGrant(t)
	if g.LicenseID != 9007199254740993 || g.BindingGeneration != 9223372036854775807 {
		t.Fatal("64-bit precision lost")
	}
	seed := sha256.Sum256([]byte(v.SeedLabel))
	key := ed25519.NewKeyFromSeed(seed[:])
	public, err := hex.DecodeString(v.PublicKeyHex)
	if err != nil || !bytes.Equal(public, key.Public().(ed25519.PublicKey)) {
		t.Fatal("reference public key mismatch")
	}
	canonical, err := CanonicalGrant(v.Grant)
	if err != nil || string(canonical) != v.Canonical {
		t.Fatalf("canonical mismatch: %v", err)
	}
	input := GrantPurpose + string(canonical)
	h := sha256.Sum256([]byte(input))
	if input != v.SigningInput || hex.EncodeToString(h[:]) != v.SigningInputSHA256 {
		t.Fatal("signing input mismatch")
	}
	signed, err := SignGrant(g, key)
	if err != nil || signed.Signature != v.Signature || string(signed.Grant) != v.Canonical {
		t.Fatalf("reference signature mismatch: %v", err)
	}
	verified, err := VerifyGrant(SignedGrant{Grant: v.Grant, Signature: v.Signature}, public)
	if err != nil || !reflect.DeepEqual(verified, g) {
		t.Fatalf("verify reference: %v", err)
	}
	envelope, err := json.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeSignedGrant(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyGrant(decoded, public); err != nil {
		t.Fatal(err)
	}
}

func TestM102CanonicalOrderEscapesAndUnicode(t *testing.T) {
	v := loadVectors(t)
	variants := []string{string(v.Grant), v.Canonical,
		strings.ReplaceAll(v.Canonical, "😀", `\ud83d\ude00`),
		strings.ReplaceAll(v.Canonical, "/", `\/`),
		strings.ReplaceAll(v.Canonical, `\u003c`, "<"),
		strings.ReplaceAll(v.Canonical, "测试", `\u6d4b\u8bd5`),
	}
	for _, raw := range variants {
		result, err := CanonicalGrant([]byte(raw))
		if err != nil || string(result) != v.Canonical {
			t.Fatalf("encoding mismatch: %v", err)
		}
	}
	g := testGrant(t)
	g.Features[0], g.Features[1] = g.Features[1], g.Features[0]
	result, err := g.Canonical()
	if err != nil || string(result) == v.Canonical {
		t.Fatal("array order must be preserved")
	}
	g = testGrant(t)
	g.CustomerName = strings.ReplaceAll(g.CustomerName, "e\u0301", "é")
	result, err = g.Canonical()
	if err != nil || string(result) == v.Canonical {
		t.Fatal("Unicode normalization must not be implicit")
	}
}

func TestM102GrantRejectsAmbiguousJSON(t *testing.T) {
	v := loadVectors(t)
	invalid := map[string]string{
		"duplicate":         `{"schema":"v1",` + v.Canonical[1:],
		"escaped duplicate": `{"sche\u006da":"v1",` + v.Canonical[1:],
		"trailing document": v.Canonical + ` {}`,
		"invalid utf8":      strings.Replace(v.Canonical, "测试", string([]byte{0xff}), 1),
		"high surrogate":    strings.Replace(v.Canonical, "测试", `\ud800`, 1),
		"low surrogate":     strings.Replace(v.Canonical, "测试", `\udc00`, 1),
		"unpaired high":     strings.Replace(v.Canonical, "测试", `\ud800\u0061`, 1),
		"oversize":          strings.Repeat(" ", MaxDocumentBytes) + v.Canonical,
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(v.Canonical), &fields); err != nil {
		t.Fatal(err)
	}
	for _, name := range grantFields {
		copyFields := make(map[string]json.RawMessage)
		for k, value := range fields {
			if k != name {
				copyFields[k] = value
			}
		}
		raw, err := json.Marshal(copyFields)
		if err != nil {
			t.Fatal(err)
		}
		invalid["missing "+name] = string(raw)
	}
	replacements := map[string][]string{
		"schema": {`"v2"`, `null`}, "license_id": {`9007199254740993`, `"0"`, `"01"`, `"-1"`, `"9223372036854775808"`, `"18446744073709551616"`, `"1e2"`},
		"binding_generation": {`"0"`, `"+1"`, `"1.0"`, `"9223372036854775808"`},
		"node_limit":         {`1.0`, `1e2`, `-0`, `-1`, `0`, `2147483648`, `"2"`, `null`, `true`},
		"grace_days":         {`-1`, `2147483648`}, "features": {`null`, `[null]`, `[1]`, `["waf","waf"]`, `[""]`, `{}`, `[[[[[[]]]]]]`},
		"customer_name": {`""`}, "deployment_id": {`"00000000-0000-0000-0000-000000000000"`, `"not-uuid"`},
		"bound_ip":          {`"example.test"`, `"2001:0db8::42"`, `"fe80::1%en0"`, `"::ffff:192.0.2.1"`},
		"machine_code_hash": {`"NOT-A-HASH"`},
		"issued_at":         {`"2026-10-13T00:00:00+00:00"`, `"2026-10-13T00:00:00.000Z"`, `"2026-10-12T23:59:59Z"`, `"0000-01-01T00:00:00Z"`},
		"expires_at":        {`"2026-10-13T00:00:00Z"`}, "offline_lease_until": {`"2026-10-13T00:00:00Z"`},
	}
	for field, values := range replacements {
		for _, value := range values {
			invalid[field+"="+value] = strings.Replace(v.Canonical, `"`+field+`":`+string(fields[field]), `"`+field+`":`+value, 1)
		}
	}
	invalid["unknown"] = `{"extra":"value",` + v.Canonical[1:]
	invalid["wrong case"] = strings.Replace(v.Canonical, `"schema":`, `"Schema":`, 1)
	for name, raw := range invalid {
		t.Run(name, func(t *testing.T) {
			if _, err := CanonicalGrant([]byte(raw)); err == nil {
				t.Fatal("accepted invalid grant")
			}
		})
	}
}

func TestM102SignaturesFailClosed(t *testing.T) {
	v := loadVectors(t)
	g := testGrant(t)
	seed := sha256.Sum256([]byte(v.SeedLabel))
	key := ed25519.NewKeyFromSeed(seed[:])
	public := key.Public().(ed25519.PublicKey)
	wrongSeed := sha256.Sum256([]byte("CDN-GO TEST ONLY WRONG KEY"))
	wrongKey := ed25519.NewKeyFromSeed(wrongSeed[:])
	for _, signature := range []string{"", v.Signature + "=", v.Signature + "\n", strings.Repeat("A", 86), base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(v.Canonical))), base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte("cdn-go-release-v1\n"+v.Canonical)))} {
		if _, err := VerifyGrant(SignedGrant{Grant: v.Grant, Signature: signature}, public); !errors.Is(err, ErrSignature) {
			t.Fatalf("bad signature accepted: %v", err)
		}
	}
	if _, err := VerifyGrant(SignedGrant{Grant: v.Grant, Signature: v.Signature}, wrongKey.Public().(ed25519.PublicKey)); !errors.Is(err, ErrSignature) {
		t.Fatal(err)
	}
	if _, err := VerifyGrant(SignedGrant{Grant: v.Grant, Signature: v.Signature}, nil); !errors.Is(err, ErrKey) {
		t.Fatal(err)
	}
	for _, candidate := range []ed25519.PrivateKey{nil, make([]byte, 32), make([]byte, 64)} {
		if _, err := SignGrant(g, candidate); !errors.Is(err, ErrKey) {
			t.Fatal(err)
		}
	}
	for _, mutate := range []func(*Grant){
		func(g *Grant) { g.LicenseID++ }, func(g *Grant) { g.CustomerName += "x" }, func(g *Grant) { g.DeploymentID = "22345678-1234-4234-8234-123456789abc" },
		func(g *Grant) { g.BoundIP = "192.0.2.1" }, func(g *Grant) { g.MachineCodeHash = strings.Repeat("a", 64) }, func(g *Grant) { g.NodeLimit++ }, func(g *Grant) { g.Features = append(g.Features, "extra") },
		func(g *Grant) { g.ValidFrom = "2026-10-12T00:00:00Z" }, func(g *Grant) { g.ExpiresAt = "2027-10-14T00:00:00Z" }, func(g *Grant) { g.GraceDays++ }, func(g *Grant) { g.OfflineLeaseUntil = "2026-10-17T00:00:00Z" }, func(g *Grant) { g.IssuedAt = "2026-10-13T00:00:01Z" }, func(g *Grant) { g.BindingGeneration-- },
	} {
		changed := testGrant(t)
		mutate(&changed)
		raw, err := changed.Canonical()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = VerifyGrant(SignedGrant{Grant: raw, Signature: v.Signature}, public); !errors.Is(err, ErrSignature) {
			t.Fatal("tamper accepted", err)
		}
	}
	g.Schema = "v2"
	if _, err := SignGrant(g, key); !errors.Is(err, ErrSchema) {
		t.Fatal(err)
	}
	// U-009: a commercial grace grant can be signed after expires_at; M2 decides runtime mode.
	g = testGrant(t)
	g.ExpiresAt = "2026-10-12T23:59:59Z"
	g.ValidFrom = "2026-10-01T00:00:00Z"
	signed, err := SignGrant(g, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyGrant(signed, public); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"grant":` + v.Canonical + `,"signature":"` + v.Signature + `","signature":"bad"}`, `{"grant":` + v.Canonical + `,"signature":"x","extra":"x"}`, `{"grant":null,"signature":"x"}`} {
		if _, err := DecodeSignedGrant([]byte(raw)); err == nil {
			t.Fatal("ambiguous envelope accepted")
		}
	}
}

func FuzzM102CanonicalGrant(f *testing.F) {
	v := loadVectors(f)
	f.Add([]byte(v.Canonical))
	f.Add([]byte(`{"schema":"v1","customer_name":"\ud800"}`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		canonical, err := CanonicalGrant(raw)
		if err != nil {
			return
		}
		again, err := CanonicalGrant(canonical)
		if err != nil || !bytes.Equal(canonical, again) {
			t.Fatalf("not idempotent: %v", err)
		}
	})
}
