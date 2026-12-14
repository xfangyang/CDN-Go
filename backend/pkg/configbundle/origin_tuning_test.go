package configbundle

import (
	"encoding/json"
	"slices"
	"testing"
)

// M6-03 A3 / §9.9 回源设置与 SSL 配置: more load methods, origin timeouts,
// keepalive and TLS options are typed and capability gated.
func TestM603OriginTuningAndSiteTLS(t *testing.T) {
	pool := func(method string, backup bool) OriginPolicy {
		o := l2TestSite().Origin
		o.Servers = []OriginServer{{Address: o.Address, Weight: 1}, {Address: "192.0.2.21", Weight: 1, Backup: backup}}
		o.LoadMethod = method
		return o
	}
	for _, m := range []string{"URL_HASH", "LEAST_CONN", "RANDOM"} {
		if pool(m, false).Validate() != nil {
			t.Fatal("load method rejected", m)
		}
	}
	if pool("LEAST_CONN", true).Validate() != nil || pool("URL_HASH", true).Validate() == nil || pool("RANDOM", true).Validate() == nil {
		t.Fatal("backup servers only with round robin and least_conn")
	}
	o := l2TestSite().Origin
	o.ConnectTimeout, o.ReadTimeout, o.Keepalive, o.SSLProtocols = 10, 120, true, []string{"TLSv1.2", "TLSv1.3"}
	if o.Validate() != nil || !o.UsesTuning() {
		t.Fatal("tuning", o)
	}
	for _, bad := range []func(*OriginPolicy){
		func(o *OriginPolicy) { o.ConnectTimeout = 76 },
		func(o *OriginPolicy) { o.ReadTimeout = 3601 },
		func(o *OriginPolicy) { o.SSLProtocols = []string{"SSLv3"} },
		func(o *OriginPolicy) { o.SSLProtocols = []string{} },
	} {
		c := o
		bad(&c)
		if c.Validate() == nil {
			t.Fatal("invalid tuning accepted", c)
		}
	}

	site := l2TestSite()
	site.HTTPSPorts, site.CertificateID = []int{443}, "1"
	site.HTTPS = &HTTPSOptions{HTTP2: true, SSLProtocols: []string{"TLSv1.2"}, SSLCiphers: "ECDHE-RSA-AES128-GCM-SHA256", OCSPStapling: true}
	if site.validateHTTPS() != nil || !site.HTTPS.UsesTLS() {
		t.Fatal("tls options")
	}
	site.HTTPS.HTTP3 = true
	if site.validateHTTPS() == nil {
		t.Fatal("HTTP/3 needs TLSv1.3")
	}
	site.HTTPS.HTTP3, site.HTTPS.SSLCiphers = false, "bad cipher;"
	if site.validateHTTPS() == nil {
		t.Fatal("cipher syntax")
	}

	b := l2TestBundle()
	plain := l2TestSite()
	b.Sites = []json.RawMessage{marshalTest(t, plain)}
	required := RequiredCapabilities(b)
	if slices.Contains(required, OriginTuningCapability) || slices.Contains(required, SiteTLSCapability) {
		t.Fatal("defaults keep earlier capabilities", required)
	}
	plain.Origin = pool("LEAST_CONN", false)
	site.HTTPS.SSLCiphers = ""
	b.Sites = []json.RawMessage{marshalTest(t, plain), marshalTest(t, site)}
	required = RequiredCapabilities(b)
	if !slices.Contains(required, OriginTuningCapability) || !slices.Contains(required, SiteTLSCapability) {
		t.Fatal("tuning and TLS need their capabilities", required)
	}
}
