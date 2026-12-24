package render

import (
	"bytes"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/l2policy"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func m406Bundle(t *testing.T) configbundle.Bundle {
	t.Helper()
	b := configbundle.Empty(configbundle.Node{ID: "7", AreaID: "1", Type: "L1", IPs: []string{"192.0.2.7"},
		L2Policy: &configbundle.L2NodePolicy{Context: l2policy.Context{AreaID: "1", IsOverseas: true, Labels: []string{}}, TrustedL1: []configbundle.L1Peer{}}},
		configbundle.Keys{Day: "2026-11-03", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x54}, 32))})
	b.SchemaVersion = configbundle.L2SchemaVersion
	expression := l2policy.BuiltinOverseas()
	b.L2 = &configbundle.L2Snapshot{Configs: []configbundle.L2Config{{ID: "1", Mode: "CACHE_ONLY", LoadMethod: "URL_HASH",
		Members: []l2policy.Member{{NodeID: "8", Weight: 3, Condition: &expression}, {NodeID: "9", Weight: 1}}}},
		Nodes: []configbundle.L2Node{{ID: "8", MainIP: "192.0.2.8", ProbePort: 18080, Available: false}, {ID: "9", MainIP: "192.0.2.9", ProbePort: 18081, Available: true}}}
	site := configbundle.HTTPSitePolicy{SitePolicy: configbundle.SitePolicy{ID: "5", UserID: "1", UserPackageID: "1", Hosts: []string{"site.test.invalid"},
		HTTPPorts: []int{80, 8080}, HTTPSPorts: []int{}, DisableReasons: []string{}, LogOptions: configbundle.LogOptions{RequestBodyLimitKiB: 4}},
		Origin: configbundle.OriginPolicy{Address: "origin.test.invalid", Protocol: "FOLLOW_SCHEME_PORT", HTTPPort: 18088, HTTPSPort: 19443, HostMode: "FIXED", FixedHost: "origin.test.invalid:18088"},
		Cache:  configbundle.CachePolicy{Rules: []configbundle.CacheRule{{Scope: "ALL", TTLSeconds: 42, IgnoreQuery: true, Bypass: []configbundle.CacheBypass{{Field: "ARG", Name: "skip", Pattern: "^yes$"}}}}}, L2ConfigID: "1"}
	raw, err := json.Marshal(site)
	if err != nil {
		t.Fatal(err)
	}
	b.Sites = []json.RawMessage{raw}
	return b
}

// R-SITE-05: every real HTTPS listener rejects missing/unknown SNI before a
// certificate is served, including shared nonstandard ports and custom bind IPs.
func TestM406AllHTTPSListenersHaveOneRejectingDefault(t *testing.T) {
	b := m406Bundle(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certificate := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TEST ONLY M406"},
		DNSNames: []string{"site.test.invalid", "other.test.invalid"}, NotBefore: time.Now().Add(-time.Minute),
		NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cert := configbundle.CertificatePolicy{ID: "1", CertificatePEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		PrivateKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}))}
	certRaw, err := json.Marshal(cert)
	if err != nil {
		t.Fatal(err)
	}
	b.Certificates, b.Node.L2Policy.TrustedCAPEM = []json.RawMessage{certRaw}, cert.CertificatePEM
	site, err := configbundle.ParseV2Site(b.Sites[0])
	if err != nil {
		t.Fatal(err)
	}
	site.HTTPSPorts, site.CertificateID = []int{443, 8444}, "1"
	b.Sites = []json.RawMessage{}
	for index := range 2 {
		if index == 1 {
			site.ID, site.Hosts = "6", []string{"other.test.invalid"}
		}
		raw, err := json.Marshal(site)
		if err != nil {
			t.Fatal(err)
		}
		b.Sites = append(b.Sites, raw)
	}
	for _, binding := range []string{"0.0.0.0:443", "127.0.0.2:19443"} {
		work := t.TempDir()
		r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime"), HTTPSListen: binding}
		dir := filepath.Join(work, "generation")
		if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "conf/sites/000-default-https.conf"))
		if err != nil {
			t.Fatal(err)
		}
		expected := 1
		if binding == "127.0.0.2:19443" {
			expected = 2
			if !strings.Contains(string(raw), "listen 127.0.0.2:443 ssl default_server") {
				t.Fatal("custom HTTPS IP lost", string(raw))
			}
		}
		if strings.Count(string(raw), "ssl_reject_handshake on;") != expected || strings.Count(string(raw), ":8444 ssl default_server") != 1 {
			t.Fatal("HTTPS defaults are missing or duplicated", string(raw))
		}
	}
}

// R-L2-01/03/U-065: disabled conditional members cannot enable an unconditional fallback.
func TestM406RenderTypedOriginCacheAndConditionPool(t *testing.T) {
	work := t.TempDir()
	dir := filepath.Join(work, "generation")
	b := m406Bundle(t)
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime")}
	if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "policy/l2-runtime.json"))
	if err != nil {
		t.Fatal(err)
	}
	var derived l2RuntimePolicy
	if err = json.Unmarshal(raw, &derived); err != nil {
		t.Fatal(err)
	}
	if len(derived.Configs) != 1 || len(derived.Configs[0].Candidates) != 1 || derived.Configs[0].Candidates[0].NodeID != "8" || derived.Nodes[0].Available {
		t.Fatal("condition pool changed due to eligibility", derived)
	}
	raw, err = os.ReadFile(filepath.Join(dir, "conf/sites/5.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"server origin.test.invalid:18088;", "server origin.test.invalid:80;", "server origin.test.invalid:8080;", "proxy_cache_valid 200 42s;", "proxy_cache off;", "proxy_set_header X-CDN-L1 $cdn_l1_identity;", "proxy_ssl_name $cdn_proxy_sni;", "set $cdn_cache_key", "set $cdn_cache_bypass"} {
		if !strings.Contains(string(raw), want) {
			t.Fatal("missing explicit runtime contract", want)
		}
	}
	if strings.Contains(string(raw), "18080") || strings.Contains(string(raw), "18081") {
		t.Fatal("probe port entered business proxy")
	}
	for _, name := range []string{"policy/config.json", "policy/l2-runtime.json", "conf/sites/5.conf"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("runtime file not private", name, err)
		}
	}
	b.Node.Type = "L2"
	if _, err = r.Render(filepath.Join(work, "recursive"), b, configbundle.Metadata{NodeID: 7, Version: 2, Schema: 2, SHA256: strings.Repeat("b", 64)}); err == nil {
		t.Fatal("recursive L2 routing accepted")
	}
}

// R-SITE-06：强制缓存忽略源站缓存头，忽略 Vary 只留一份副本并向源站要未压缩内容；
// 没开这两项的网站配置不变。
func TestCacheRuleForceAndIgnoreVary(t *testing.T) {
	work := t.TempDir()
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime")}
	render := func(name string, change func(*configbundle.HTTPSitePolicy)) string {
		b := m406Bundle(t)
		site, err := configbundle.ParseV2Site(b.Sites[0])
		if err != nil {
			t.Fatal(err)
		}
		change(&site)
		raw, err := json.Marshal(site)
		if err != nil {
			t.Fatal(err)
		}
		b.Sites = []json.RawMessage{raw}
		dir := filepath.Join(work, name)
		if _, err := r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
			t.Fatal(err)
		}
		conf, err := os.ReadFile(filepath.Join(dir, "conf/sites/5.conf"))
		if err != nil {
			t.Fatal(err)
		}
		return string(conf)
	}
	plain := render("plain", func(*configbundle.HTTPSitePolicy) {})
	if strings.Contains(plain, "proxy_ignore_headers") || strings.Contains(plain, "Accept-Encoding") {
		t.Fatal("untouched rule changed", plain)
	}
	forced := render("forced", func(s *configbundle.HTTPSitePolicy) { s.Cache.Rules[0].Force = true })
	if !strings.Contains(forced, "proxy_ignore_headers Cache-Control Expires X-Accel-Expires;") {
		t.Fatal("force cache missing", forced)
	}
	both := render("both", func(s *configbundle.HTTPSitePolicy) {
		s.Cache.Rules[0].Force, s.Cache.Rules[0].IgnoreVary = true, true
	})
	for _, want := range []string{"proxy_ignore_headers Cache-Control Expires X-Accel-Expires Vary;", `proxy_set_header Accept-Encoding "";`} {
		if !strings.Contains(both, want) {
			t.Fatal("missing", want, both)
		}
	}
}

// R-SITE-06 分片回源：只有开了开关、运行包又带分片模块时才分片；否则整文件回源。
func TestCacheRuleSlice(t *testing.T) {
	for _, c := range []struct{ rule, module bool }{{false, true}, {true, false}, {true, true}} {
		work := t.TempDir()
		b := m406Bundle(t)
		site, err := configbundle.ParseV2Site(b.Sites[0])
		if err != nil {
			t.Fatal(err)
		}
		site.Cache.Rules[0].Slice = c.rule
		raw, err := json.Marshal(site)
		if err != nil {
			t.Fatal(err)
		}
		b.Sites = []json.RawMessage{raw}
		r := Renderer{EdgeRoot: filepath.Join(work, "edge"), RuntimeHome: filepath.Join(work, "runtime"), Slice: c.module}
		dir := filepath.Join(work, "generation")
		if _, err = r.Render(dir, b, configbundle.Metadata{NodeID: 7, Version: 1, Schema: 2, SHA256: strings.Repeat("a", 64)}); err != nil {
			t.Fatal(err)
		}
		conf, err := os.ReadFile(filepath.Join(dir, "conf/sites/5.conf"))
		if err != nil {
			t.Fatal(err)
		}
		sliced := c.rule && c.module
		for _, line := range []string{"slice 1m;", "proxy_cache_key $cdn_cache_key$slice_range;", "proxy_cache_valid 200 206 42s;", "proxy_set_header Range $slice_range;", `proxy_set_header Accept-Encoding "";`} {
			if strings.Contains(string(conf), line) != sliced {
				t.Fatal(c, "slice directive", line, string(conf))
			}
		}
	}
}
