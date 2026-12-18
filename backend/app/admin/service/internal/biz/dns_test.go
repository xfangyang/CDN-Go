package biz

import (
	"fmt"
	"strings"
	"testing"

	"cdn-go/pkg/dnsprovider"
	"github.com/stretchr/testify/require"
)

// M4-02/U-056: exact credential shapes, safe parse failures and no secret formatting.
func TestM402CredentialAndDomainPolicy(t *testing.T) {
	for _, test := range []struct{ provider, raw string }{
		{"aliyun", `{"credentials":{"access_key_id":"FAKE_M402_ID","access_key_secret":"FAKE_M402_SECRET"}}`},
		{"dnspod", `{"credentials":{"secret_id":"FAKE_M402_ID","secret_key":"FAKE_M402_SECRET"}}`},
		{"dnspod", `{"credentials":{"login_token":"0,FAKE_M402_TOKEN"},"contact_email":"m402@example.invalid"}`},
		{"dnspod_intl", `{"credentials":{"login_token":"0,FAKE_M402_TOKEN"},"contact_email":"m402@example.invalid"}`},
		{"huaweicloud", `{"credentials":{"access_key":"FAKE_M402_ID","secret_key":"FAKE_M402_SECRET"}}`},
		{"cloudflare", `{"credentials":{"api_token":"FAKE_M402_SECRET"}}`},
		{"dnsla", `{"credentials":{"api_id":"FAKE_M712_ID","api_secret":"FAKE_M402_SECRET"}}`},
		{"dns51", `{"credentials":{"api_key":"FAKE_M712_KEY","api_secret":"FAKE_M402_SECRET"}}`},
		{"dnscom", `{"credentials":{"api_key":"FAKE_M712_KEY","api_secret":"FAKE_M402_SECRET"}}`},
		{"jdcloud", `{"credentials":{"access_key_id":"FAKE_M712_ID","access_key_secret":"FAKE_M402_SECRET"}}`},
	} {
		t.Run(test.provider+test.raw[:14], func(t *testing.T) {
			v, e := ParseDNSCredentials(test.provider, test.raw)
			require.NoError(t, e)
			require.NotContains(t, fmt.Sprintf("%v %+v %#v", v, v, v), "FAKE_M402_SECRET")
		})
	}
	for _, raw := range []string{"", strings.Repeat("x", 16385), "FAKE_M402_SECRET", `{}`, `{"credentials":{"api_token":"FAKE_M402_SECRET"},"endpoint":"https://invalid.test"}`, `{"credentials":{"api_token":"FAKE_M402_SECRET","unknown":"x"}}`, `{"credentials":{"api_token":"FAKE_M402_SECRET"}} {}`, `{"credentials":{"api_token":"bad\nheader"}}`} {
		_, e := ParseDNSCredentials("cloudflare", raw)
		require.Error(t, e)
		require.NotContains(t, e.Error(), "FAKE_M402_SECRET")
	}
	_, e := ParseDNSCredentials("unknown", `{"credentials":{"api_token":"FAKE_M402_TOKEN"}}`)
	require.Error(t, e)
	for _, name := range []string{"", "a", "bad..example.test", "https://example.test", "*.example.test", "a_1.example.test", "127.0.0.1", strings.Repeat("x", 254) + ".test"} {
		_, e := DNSName(name)
		require.Error(t, e, name)
	}
	name, e := DNSName(" ExAmPlE.Co.UK. ")
	require.NoError(t, e)
	require.Equal(t, "example.co.uk", name)
	for _, reason := range []string{"NOT_FOUND", "IN_USE", "CONFLICT_REVISION", "TARGET_CHANGED", "FOREIGN_RECORD", "UNCERTAIN_EFFECT", "PROVIDER_UNAVAILABLE", "PROVIDER_REJECTED", "PROVIDER_RATE_LIMITED", "PROVIDER_LINES_EMPTY", "INVALID_RECORD"} {
		require.NotEmpty(t, DNSError(reason).Error())
	}
}

// M4-02/R-DNS-05/07 and U-054: full native units and opaque target keys.
func TestM402DesiredAndReadbackPolicy(t *testing.T) {
	base := func() *DNSDesired {
		return &DNSDesired{Key: "FAKE_M402", Kind: "LINE_A", Operation: "UPSERT", RootDomainID: 1, Record: dnsprovider.Record{Name: "m402.example.test", Type: "A", Values: []string{"192.0.2.1"}, TTL: 600}, NodeIDs: []uint64{1}, NodeIPIDs: []uint64{2}, DependsOn: []uint64{3}}
	}
	require.Error(t, ValidateDNSDesired(nil))
	for _, change := range []func(*DNSDesired){func(d *DNSDesired) { d.Key = "" }, func(d *DNSDesired) { d.RootDomainID = 0 }, func(d *DNSDesired) { d.Operation = "ANY" }, func(d *DNSDesired) { d.Kind = "UNKNOWN" }, func(d *DNSDesired) { d.Record.Name = "relative" }, func(d *DNSDesired) { d.Record.TTL = 0 }, func(d *DNSDesired) { d.Record.Values = nil }, func(d *DNSDesired) { d.Record.Values = []string{"2001:db8::1"} }, func(d *DNSDesired) { d.NodeIDs = []uint64{0} }, func(d *DNSDesired) { d.NodeIPIDs = []uint64{0} }, func(d *DNSDesired) { d.DependsOn = []uint64{0} }} {
		d := base()
		change(d)
		require.Error(t, ValidateDNSDesired(d))
	}
	d := base()
	require.NoError(t, ValidateDNSDesired(d))
	require.Equal(t, "DEFAULT", d.Record.Line)
	d.Kind = "PACKAGE_CNAME"
	d.Record.Type = "CNAME"
	d.Record.Values = []string{"TARGET.EXAMPLE.TEST."}
	require.NoError(t, ValidateDNSDesired(d))
	require.Equal(t, []string{"target.example.test"}, d.Record.Values)
	d.Record.Values = []string{"target.example.test", "other.example.test"}
	require.Error(t, ValidateDNSDesired(d))
	d.Record.Values = []string{"relative"}
	require.Error(t, ValidateDNSDesired(d))
	a := dnsprovider.Record{Name: "m402.example.test", Type: "A", Values: []string{"192.0.2.1", "192.0.2.2"}, TTL: 600, Line: "DEFAULT", Enabled: true}
	b := a
	b.Values = []string{"192.0.2.2", "192.0.2.1"}
	require.True(t, DNSRecordEqual(a, b))
	w := int64(20)
	b.Weight = &w
	require.False(t, DNSRecordEqual(a, b))
	require.True(t, DNSIntentMatches(b, a))
	a.Weight = &w
	require.True(t, DNSRecordEqual(a, b))
	for _, state := range []string{"", "ACTIVE", "ENABLE", "enabled", "DISABLE", "DISABLED", "PAUSE", "PAUSED", "FREEZE"} {
		require.True(t, DNSRecordReady(dnsprovider.Record{State: state}))
	}
	for _, state := range []string{"PENDING_CREATE", "PENDING_UPDATE", "ERROR", "UNKNOWN"} {
		require.False(t, DNSRecordReady(dnsprovider.Record{State: state}))
	}
}
