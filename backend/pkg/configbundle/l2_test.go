package configbundle

import (
	"bytes"
	"compress/gzip"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"strings"
	"testing"
	"time"

	"cdn-go/pkg/l2policy"
)

func l2TestBundle() Bundle {
	b := testBundle()
	b.SchemaVersion = L2SchemaVersion
	b.Node.L2Policy = &L2NodePolicy{Context: l2policy.Context{AreaID: b.Node.AreaID, Labels: []string{}}, TrustedL1: []L1Peer{}}
	b.L2 = &L2Snapshot{Configs: []L2Config{{ID: "5", Mode: "CACHE_ONLY", LoadMethod: "URL_HASH", Members: []l2policy.Member{{NodeID: "8", Weight: 1}}}}, Nodes: []L2Node{{ID: "8", MainIP: "192.0.2.8", ProbePort: 8080, Available: true}}}
	return b
}
func l2TestSite() HTTPSitePolicy {
	return HTTPSitePolicy{SitePolicy: SitePolicy{ID: "7", UserID: "1", UserPackageID: "2", Hosts: []string{"site.test.invalid"}, HTTPPorts: []int{8081}, HTTPSPorts: []int{}, DisableReasons: []string{}, LogOptions: LogOptions{RequestBodyLimitKiB: 4}}, Origin: OriginPolicy{Address: "192.0.2.20", Protocol: "HTTP", HTTPPort: 9080, HTTPSPort: 9443, HostMode: "FIXED", FixedHost: "origin.test.invalid:9080"}, Cache: CachePolicy{Rules: []CacheRule{{Scope: "ALL", TTLSeconds: 60, Bypass: []CacheBypass{}}}}, L2ConfigID: "5"}
}
func marshalTest(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// M4-06/U-065: schema 1 remains closed, and changing a version number cannot
// magically make a legacy payload schema 2. New features require real types and
// both a version declaration and the capability, including metadata-only sites[].
func TestM406VersionedTypedSectionsAndCapabilityGate(t *testing.T) {
	legacy := testBundle()
	if err := legacy.Validate(); err != nil {
		t.Fatal(err)
	}
	legacy.SchemaVersion = L2SchemaVersion
	if err := legacy.Validate(); err == nil {
		t.Fatal("legacy payload accepted merely by changing version")
	}
	b := l2TestBundle()
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	if b.Sites == nil || len(b.Sites) != 0 {
		t.Fatal("metadata-only snapshot fabricated production websites")
	}
	wire, err := Encode(b)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(wire)
	if err != nil || decoded.SchemaVersion != L2SchemaVersion || decoded.L2.Configs[0].ID != "5" || decoded.Node.L2Policy.Context.AreaID != b.Node.AreaID {
		t.Fatal("typed snapshot roundtrip failed", err)
	}
	if CheckCapabilities(L2SchemaVersion, RequiredCapabilities(b), nil, []uint32{1, 2}) == nil {
		t.Fatal("schema alone authorized missing capability")
	}
	if CheckCapabilities(L2SchemaVersion, RequiredCapabilities(b), []string{L2Capability}, []uint32{1}) == nil {
		t.Fatal("capability authorized missing schema")
	}
	if CheckCapabilities(L2SchemaVersion, RequiredCapabilities(b), []string{L2Capability}, []uint32{1, 2}) != nil {
		t.Fatal("declared schema/capability rejected")
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m := Metadata{NodeID: 9007199254740993, Version: 17, Schema: L2SchemaVersion, SHA256: SHA256(wire), Size: int64(len(wire))}
	m.Signature, err = Sign(private, m)
	if err != nil || Verify(public, m, wire) != nil {
		t.Fatal("schema2 signed bytes rejected", err)
	}
	m.Schema = SchemaVersion
	if Verify(public, m, wire) == nil {
		t.Fatal("schema was not signature-bound")
	}
	for _, alter := range []func(*Bundle){
		func(b *Bundle) { b.SchemaVersion = SchemaVersion },
		func(b *Bundle) { b.Node.L2Policy = nil },
		func(b *Bundle) { b.Node.L2Policy.Context.AreaID = "99" },
		func(b *Bundle) { b.Node.L2Policy.Context.Labels = nil },
		func(b *Bundle) { b.Node.L2Policy.TrustedL1 = nil },
		func(b *Bundle) { b.Node.Type = "L2" },
		func(b *Bundle) { b.L2.Nodes[0].MainIP = "127.0.0.1" },
		func(b *Bundle) { b.L2.Nodes[0].ProbePort = 0 },
		func(b *Bundle) { b.L2.Configs[0].Members[0].NodeID = "999" },
		func(b *Bundle) { b.L2.Configs[0].Members[0].Weight = 101 },
		func(b *Bundle) { b.L2.Configs[0].Mode = "GUESS" },
		func(b *Bundle) { b.Streams = []json.RawMessage{json.RawMessage(`{"l2_config_id":"5"}`)} },
		func(b *Bundle) { b.Sites = []json.RawMessage{json.RawMessage(`{}`)} },
		func(b *Bundle) { b.Certificates = []json.RawMessage{json.RawMessage(`{}`)} },
	} {
		bad := l2TestBundle()
		alter(&bad)
		if _, err := Encode(bad); err == nil {
			t.Fatal("invalid typed snapshot accepted")
		}
	}
	legacy = testBundle()
	wire, err = Encode(legacy)
	if err != nil {
		t.Fatal(err)
	}
	r, err := gzip.NewReader(bytes.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(r)
	if err != nil || r.Close() != nil {
		t.Fatal("cannot read legacy wire", err)
	}
	if bytes.Contains(raw, []byte(`l2_policy`)) || !bytes.Contains(raw, []byte(`"sites":[],"streams":[],"certificates":[]`)) || !bytes.Contains(raw, []byte(`"l2":null`)) {
		t.Fatal("historical wire changed shape")
	}
}

// M4-06/U-065/R-SITE-05: origins, cache, certificates and references are closed
// typed sub-contracts. The old ParseSite remains strict for its old fixtures.
func TestM406SitePolicyStrictTypesAndCanonicalBytes(t *testing.T) {
	site := l2TestSite()
	raw := marshalTest(t, site)
	if _, err := ParseV2Site(raw); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseSite(raw); err == nil {
		t.Fatal("legacy parser silently accepted new schema")
	}
	for _, bad := range []string{
		strings.Replace(string(raw), `"ttl_seconds":60`, `"ttl_seconds":0`, 1),
		strings.Replace(string(raw), `"rules":[`, `"unknown":1,"rules":[`, 1),
		strings.Replace(string(raw), `"origin":{`, `"origin":{"unknown":1,`, 1),
		strings.Replace(string(raw), `"origin":{`, `"Origin":{`, 1),
		strings.Replace(string(raw), `"rules":[`, `"rules":null,"unused":[`, 1),
		strings.Replace(string(raw), `"l2_config_id":"5"`, `"l2_config_id":"05"`, 1),
		strings.Replace(string(raw), `"address":"192.0.2.20"`, `"address":"a;return 200"`, 1),
		strings.Replace(string(raw), `"fixed_host":"origin.test.invalid:9080"`, `"fixed_host":"origin.test.invalid\r\nX-Fake: 1"`, 1),
	} {
		if _, err := ParseV2Site([]byte(bad)); err == nil {
			t.Fatal("invalid site sub-contract accepted")
		}
	}
	b := l2TestBundle()
	b.Sites = []json.RawMessage{raw}
	wire, err := Encode(b)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		t.Fatal("cannot reorder fixture")
	}
	reordered := marshalTest(t, fields)
	b.Sites = []json.RawMessage{reordered}
	again, err := Encode(b)
	if err != nil || !bytes.Equal(wire, again) {
		t.Fatal("typed field order changed signed bytes", err)
	}
	if !bytes.Equal(b.Sites[0], reordered) {
		t.Fatal("encoder mutated caller")
	}
	decoded, err := Decode(wire)
	if err != nil || len(decoded.Sites) != 1 {
		t.Fatal("typed website failed decode", err)
	}
	b.Sites = append(b.Sites, raw)
	if b.Validate() == nil {
		t.Fatal("duplicate website accepted")
	}
	b = l2TestBundle()
	site.L2ConfigID = "999"
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	if b.Validate() == nil {
		t.Fatal("missing L2 reference accepted")
	}
	b = l2TestBundle()
	b.Node.Type = "L2"
	b.L2 = nil
	b.Sites = []json.RawMessage{raw}
	if b.Validate() == nil {
		t.Fatal("L2-to-L2 website accepted")
	}
}

func ephemeralCertificate(t *testing.T) (CertificatePolicy, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY ephemeral CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, DNSNames: []string{"site.test.invalid"}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	return CertificatePolicy{ID: "3", CertificatePEM: ca, PrivateKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: private}))}, ca
}

// U-065: TLS trust is explicit signed material; no boolean can disable checking.
// The test generates short-lived keys in memory and never persists/logs them.
func TestM406HTTPSExplicitTrustAndCertificateReferences(t *testing.T) {
	certificate, ca := ephemeralCertificate(t)
	b := l2TestBundle()
	b.Node.L2Policy.TrustedCAPEM = ca
	b.Certificates = []json.RawMessage{marshalTest(t, certificate)}
	site := l2TestSite()
	site.HTTPSPorts = []int{8443}
	site.CertificateID = certificate.ID
	b.Sites = []json.RawMessage{marshalTest(t, site)}
	wire, err := Encode(b)
	if err != nil {
		t.Fatal("valid HTTPS contract rejected", err)
	}
	decoded, err := Decode(wire)
	if err != nil || len(decoded.Certificates) != 1 {
		t.Fatal("HTTPS wire failed", err)
	}
	b.Node.L2Policy.TrustedCAPEM = ""
	if b.Validate() == nil {
		t.Fatal("HTTPS L2 permitted with no trusted CA")
	}
	b.Node.L2Policy.TrustedCAPEM = "TEST ONLY not a CA"
	if b.Validate() == nil {
		t.Fatal("malformed trust accepted")
	}
	b.Node.L2Policy.TrustedCAPEM = ca
	b.Certificates = []json.RawMessage{}
	if b.Validate() == nil {
		t.Fatal("missing certificate reference accepted")
	}
	if _, err := ParseCertificate([]byte(`{"id":"3","certificate_pem":"TEST ONLY invalid","private_key_pem":"TEST ONLY invalid"}`)); err == nil {
		t.Fatal("invalid keypair accepted")
	}
	if _, err := ParseCertificate([]byte(`{"id":"3","certificate_pem":"TEST ONLY invalid","private_key_pem":"TEST ONLY invalid","insecure_skip_verify":true}`)); err == nil {
		t.Fatal("unknown TLS bypass accepted")
	}
}

// R-L2-03/U-065: the true peer and exact L1 ID must both agree. A forwarding
// identity or unrelated sampled IP cannot change the allowlist.
func TestM406TrustedTCPPeerAndCurrentLayerHeaders(t *testing.T) {
	peers := []L1Peer{{ID: "7", IPs: []string{"192.0.2.7", "192.0.2.70"}}}
	for _, tc := range []struct {
		ip, id string
		want   bool
	}{{"192.0.2.7", "7", true}, {"192.0.2.70", "7", true}, {"192.0.2.7", "8", false}, {"192.0.2.77", "7", false}, {"192.0.2.7", "07", false}, {"198.51.100.1", "7", false}} {
		if TrustedL1(peers, tc.ip, tc.id) != tc.want {
			t.Fatal("wrong peer identity decision", tc.ip, tc.id)
		}
	}
	status, via, err := LayerHeaders([]CacheHop{{Level: "L1", NodeID: "7", Status: "MISS"}, {Level: "L2", NodeID: "8", Status: "HIT"}})
	if err != nil || status != "HIT from L2:8, MISS from L1:7" || via != "L1:7, L2:8" {
		t.Fatal(status, via, err)
	}
	status, via, err = LayerHeaders([]CacheHop{{Level: "L1", NodeID: "7", Status: "HIT"}})
	if err != nil || status != "HIT from L1:7" || via != "L1:7" {
		t.Fatal("local cache reused historic L2 path", status, via, err)
	}
	if _, _, err = LayerHeaders([]CacheHop{{Level: "L1", NodeID: "7", Status: "HIT"}, {Level: "L2", NodeID: "8", Status: "MISS"}}); err == nil {
		t.Fatal("L2 hop invented after local HIT")
	}
	b := l2TestBundle()
	b.Node.Type = "L2"
	b.L2 = nil
	b.Node.L2Policy.TrustedL1 = peers
	if b.Validate() != nil {
		t.Fatal("L2 allowlist rejected")
	}
	b.Node.L2Policy.TrustedL1 = append(peers, L1Peer{ID: "8", IPs: []string{"192.0.2.7"}})
	if b.Validate() == nil {
		t.Fatal("ambiguous peer IP accepted")
	}
}

// R-L2-03/U-065: website entry and final origin parameters remain independent.
func TestM406WebsiteEntryHopAndFinalOriginParameters(t *testing.T) {
	l2, err := L2Hop("192.0.2.8", "https", "Site.Test.Invalid:8443", 8443)
	if err != nil || l2.Address != "192.0.2.8" || l2.Scheme != "https" || l2.Port != 8443 || l2.Host != "Site.Test.Invalid:8443" || l2.ServerName != "site.test.invalid" {
		t.Fatal(l2, err)
	}
	origin := l2TestSite().Origin
	final, err := OriginHop(origin, "https", "site.test.invalid:8443", 8443)
	if err != nil || final.Address != "192.0.2.20" || final.Scheme != "http" || final.Port != 9080 || final.Host != "origin.test.invalid:9080" || final.ServerName != "origin.test.invalid" {
		t.Fatal(final, err)
	}
	origin.Protocol = "FOLLOW_SCHEME_PORT"
	origin.HostMode = "REQUEST_HOST_PORT"
	origin.FixedHost = ""
	final, err = OriginHop(origin, "https", "site.test.invalid:8443", 8443)
	if err != nil || final.Scheme != "https" || final.Port != 8443 || final.Host != "site.test.invalid:8443" {
		t.Fatal(final, err)
	}
	origin.Protocol = "FOLLOW_SCHEME"
	origin.HostMode = "REQUEST_HOST"
	final, err = OriginHop(origin, "https", "site.test.invalid:8443", 8443)
	if err != nil || final.Port != 9443 || final.Host != "site.test.invalid" {
		t.Fatal(final, err)
	}
	if _, err = L2Hop("other.test.invalid", "http", "site.test.invalid", 80); err == nil {
		t.Fatal("L2 destination accepted a non-main-IP hostname")
	}
}
