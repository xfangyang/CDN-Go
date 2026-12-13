package data

import (
	"testing"

	"cdn-go/pkg/dnsprovider"

	"github.com/stretchr/testify/require"
)

// M6-06 / §13, R-CERT-03, decision 0008: references name an operator DNS
// account or a user DNS API by id; anything else is rejected.
func TestM606ParseDNSAPIRef(t *testing.T) {
	for raw, want := range map[string]string{"dns_account:7": "dns_account:7", "user_dns_api:12": "user_dns_api:12"} {
		ref, ok := parseDNSAPIRef(raw)
		require.True(t, ok, raw)
		require.Equal(t, want, ref.String())
	}
	for _, raw := range []string{"", "dns:1", "dns_account:", "dns_account:0", "dns_account:01", "dns_account:-1", "user_dns_api:x"} {
		_, ok := parseDNSAPIRef(raw)
		require.False(t, ok, raw)
	}
}

// M6-06 / decision 0008: a wildcard and its base share one TXT name; both
// values stay published until each is cleaned up, then nothing remains.
func TestM606DNSTXT01SharedName(t *testing.T) {
	for _, provider := range []string{"huaweicloud", "cloudflare"} {
		t.Run(provider, func(t *testing.T) {
			store := &m402Provider{rows: map[string]dnsprovider.Record{}}
			p := newDNSTXT01(&m402AccountProvider{store: store, config: dnsprovider.Config{Provider: provider}}, 0)
			ctx := t.Context()
			fqdn := "_acme-challenge.Example.test."
			require.NoError(t, p.present(ctx, fqdn, "TEST_ONLY_value_a"))
			require.NoError(t, p.present(ctx, fqdn, "TEST_ONLY_value_b"))
			var values []string
			for _, r := range store.rows {
				require.Equal(t, "_acme-challenge.example.test", r.Name)
				require.Equal(t, "TXT", r.Type)
				require.Equal(t, int64(600), r.TTL)
				values = append(values, r.Values...)
			}
			require.ElementsMatch(t, []string{"TEST_ONLY_value_a", "TEST_ONLY_value_b"}, values)
			if provider == "huaweicloud" {
				require.Len(t, store.rows, 1, "one record set holds both values")
			} else {
				require.Len(t, store.rows, 2)
			}
			require.NoError(t, p.cleanUp(ctx, fqdn, "TEST_ONLY_value_a"))
			values = nil
			for _, r := range store.rows {
				values = append(values, r.Values...)
			}
			require.Equal(t, []string{"TEST_ONLY_value_b"}, values)
			require.NoError(t, p.cleanUp(ctx, fqdn, "TEST_ONLY_value_b"))
			require.Empty(t, store.rows)
			require.NoError(t, p.cleanUp(ctx, fqdn, "TEST_ONLY_value_b"), "a second cleanup is a no-op")
		})
	}
}
