package biz

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// R-CERT-03: ACME names are normalised; a wildcard needs DNS-01.
func TestRCERT03ParseACMEDomains(t *testing.T) {
	got, err := ParseACMEDomains([]string{"WWW.Example.Test example.test", "www.example.test"}, false)
	require.NoError(t, err)
	require.Equal(t, []string{"example.test", "www.example.test"}, got)
	_, err = ParseACMEDomains([]string{"*.example.test"}, false)
	require.ErrorContains(t, err, "WILDCARD_NEEDS_DNS")
	got, err = ParseACMEDomains([]string{"*.example.test"}, true)
	require.NoError(t, err)
	require.Equal(t, []string{"*.example.test"}, got)
	for _, bad := range [][]string{nil, {""}, {"bad domain/"}, {"192.0.2.1"}} {
		_, err = ParseACMEDomains(bad, true)
		require.ErrorContains(t, err, "INVALID_DOMAINS", bad)
	}
	many := make([]string, MaxACMEDomains+1)
	for i := range many {
		many[i] = strings.Repeat("a", i%50+1) + ".n" + string(rune('a'+i%26)) + ".example.test"
	}
	_, err = ParseACMEDomains(many, false)
	require.ErrorContains(t, err, "INVALID_DOMAINS")
}

// §13: the ACME system section takes a contact address and a ZeroSSL EAB key ID.
func TestM606ACMESettingValidation(t *testing.T) {
	require.NoError(t, ValidateSystemSetting("acme", map[string]any{"email": "ops@example.test", "zerosslEabKid": "kid_123-A"}))
	require.NoError(t, ValidateSystemSetting("acme", map[string]any{"email": "", "zerosslEabKid": ""}))
	require.Error(t, ValidateSystemSetting("acme", map[string]any{"email": "Ops <ops@example.test>"}))
	require.Error(t, ValidateSystemSetting("acme", map[string]any{"zerosslEabKid": "bad kid"}))
	require.Error(t, ValidateSystemSetting("acme", map[string]any{"other": "x"}))
	require.Contains(t, SecretSections, "acme")
}

func TestM606ACMEErrorSummary(t *testing.T) {
	require.Empty(t, ACMEErrorSummary(nil))
	require.Equal(t, "网站域名的 CNAME 尚未指向本套餐，请先完成解析", ACMEErrorSummary(ACMEError("CNAME_NOT_READY")))
	require.Equal(t, "a b", ACMEErrorSummary(errors.New("a\n  b")))
	require.Len(t, ACMEErrorSummary(errors.New(strings.Repeat("x", 900))), 500)
}

// R-CERT-04: one-click names are the site's non-wildcard domains; a CNAME
// chain is accepted when it ends at the package CNAME or its line name.
func TestRCERT04SiteCertificateDomainsAndCNAME(t *testing.T) {
	require.Equal(t, []string{"a.example.test", "b.example.test"},
		SiteCertificateDomains([]string{"B.example.test.", "*.c.example.test", "a.example.test", "b.example.test"}))
	require.Empty(t, SiteCertificateDomains([]string{"*.c.example.test"}))
	require.True(t, CNAMEReady("abc123def456.cdn.example.test.", "abc123def456.cdn.example.test", "line.cdn.example.test"))
	require.True(t, CNAMEReady("LINE.cdn.example.test.", "abc123def456.cdn.example.test", "line.cdn.example.test"))
	require.False(t, CNAMEReady("www.example.test.", "abc123def456.cdn.example.test", "line.cdn.example.test"))
	require.False(t, CNAMEReady("", "abc123def456.cdn.example.test", "line.cdn.example.test"))
}
