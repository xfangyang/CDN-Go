package biz

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestS1_R_SITE_11_NormalizeSiteDomain(t *testing.T) {
	cases := map[string]SiteDomain{
		"Example.COM":         {Domain: "example.com"},
		"www.example.com.":    {Domain: "www.example.com"},
		"*.Example.com":       {Domain: "*.example.com", IsWildcard: true},
		"中文.例子.com":           {Domain: "xn--fiq228c.xn--fsqu00a.com"},
		"  a-b.example.org  ": {Domain: "a-b.example.org"},
	}
	for in, want := range cases {
		got, err := NormalizeSiteDomain(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}
	for _, bad := range []string{"", "localhost", "a.*.example.com", "*.*.example.com", "*example.com", "1.2.3.4", "example.com:80", "http://example.com", "-a.example.com", "a..b.com", strings.Repeat("a", 64) + ".com"} {
		_, err := NormalizeSiteDomain(bad)
		require.Error(t, err, bad)
	}
}

func TestS1_R_SITE_09_ParseSiteDomainsLimitAndDuplicates(t *testing.T) {
	got, err := ParseSiteDomains([]string{"a.example.com b.example.com\nC.example.com"}, 0)
	require.NoError(t, err)
	require.Len(t, got, 3)
	require.Equal(t, "c.example.com", got[2].Domain)

	_, err = ParseSiteDomains([]string{"a.example.com A.example.com"}, 0)
	require.Error(t, err)
	_, err = ParseSiteDomains([]string{" \n "}, 0)
	require.Error(t, err)

	many := make([]string, DefaultSiteDomainLimit+1)
	for i := range many {
		many[i] = "d" + strings.Repeat("x", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ".example.com"
	}
	_, err = ParseSiteDomains(many, 0)
	require.Error(t, err)
	_, err = ParseSiteDomains(many[:DefaultSiteDomainLimit], 0)
	require.NoError(t, err)
	_, err = ParseSiteDomains([]string{"a.example.com b.example.com"}, 1)
	require.Error(t, err)
}

func TestS1_R_SITE_07_ValidateSitePorts(t *testing.T) {
	p, err := ValidateSitePorts(SitePorts{HTTPEnabled: true}, nil)
	require.NoError(t, err)
	require.Equal(t, []int{80}, p.HTTPPorts)
	require.Equal(t, []int{}, p.HTTPSPorts)

	p, err = ValidateSitePorts(SitePorts{HTTPEnabled: true, HTTPSEnabled: true, ForceHTTPS: true}, nil)
	require.NoError(t, err)
	require.Equal(t, []int{443}, p.HTTPSPorts)

	// HTTPS off clears its ports.
	p, err = ValidateSitePorts(SitePorts{HTTPEnabled: true, HTTPSPorts: []int{443}}, nil)
	require.NoError(t, err)
	require.Empty(t, p.HTTPSPorts)

	allow8080 := func(port int) bool { return port == 8080 }
	for _, bad := range []SitePorts{
		{},
		{HTTPEnabled: true, HTTPPorts: []int{0}},
		{HTTPEnabled: true, HTTPPorts: []int{65536}},
		{HTTPEnabled: true, HTTPPorts: []int{80, 80}},
		{HTTPEnabled: true, HTTPPorts: []int{443}, HTTPSEnabled: true, HTTPSPorts: []int{443}},
		{HTTPEnabled: true, HTTPPorts: []int{8081}},
		{HTTPSEnabled: true, ForceHTTPS: true},
	} {
		_, err = ValidateSitePorts(bad, allow8080)
		require.Error(t, err, bad)
	}
	_, err = ValidateSitePorts(SitePorts{HTTPEnabled: true, HTTPPorts: []int{8080}}, allow8080)
	require.NoError(t, err)
}

func TestS1_R_SITE_12_SiteDisablePage(t *testing.T) {
	require.Equal(t, "", SiteDisablePage(nil))
	require.Equal(t, "site_locked", SiteDisablePage([]string{"ADMIN_LOCK"}))
	require.Equal(t, "package_expired", SiteDisablePage([]string{"PACKAGE_EXPIRED"}))
	require.Equal(t, "traffic_exhausted", SiteDisablePage([]string{"TRAFFIC_EXHAUSTED"}))
	require.Equal(t, "site_locked", SiteDisablePage([]string{"ARREARS"}))
	require.Equal(t, "site_locked", SiteDisablePage([]string{"USER"}))
}
