//go:build development && m404_review

package main

import (
	"cdn-go/pkg/dnsprovider"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// Test-only opt-in binary. No production endpoint/client override is provided.
func init() {
	dnsProviderBuilder = func(c dnsprovider.Config) (dnsprovider.Provider, error) {
		if os.Getenv("CDN_M404_DNS_STUB") != "http://127.0.0.1:7826" || c.Provider != "cloudflare" || !strings.HasPrefix(c.Credentials["api_token"], "FAKE_M404_") {
			return nil, errors.New("M404 fixture requires the exact loopback endpoint and obvious fake credentials")
		}
		c.HTTPClient = &http.Client{Transport: m404DNSTransport{}}
		return dnsprovider.New(c)
	}
}

type m404DNSTransport struct{}

func (m404DNSTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "api.cloudflare.com" {
		return nil, errors.New("unexpected M404 fixture destination")
	}
	copy := r.Clone(r.Context())
	u := *r.URL
	target, e := url.Parse("http://127.0.0.1:7826")
	if e != nil {
		return nil, e
	}
	u.Scheme = target.Scheme
	u.Host = target.Host
	copy.URL = &u
	copy.Host = u.Host
	return http.DefaultTransport.RoundTrip(copy)
}
