//go:build development && m405_review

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
		if os.Getenv("CDN_M405_DNS_STUB") != "http://127.0.0.1:7836" || c.Provider != "cloudflare" || !strings.HasPrefix(c.Credentials["api_token"], "FAKE_M405_") {
			return nil, errors.New("M405 fixture requires the exact loopback endpoint and obvious fake credentials")
		}
		c.HTTPClient = &http.Client{Transport: m405DNSTransport{}}
		return dnsprovider.New(c)
	}
}

type m405DNSTransport struct{}

func (m405DNSTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "api.cloudflare.com" {
		return nil, errors.New("unexpected M405 fixture destination")
	}
	copy := r.Clone(r.Context())
	u := *r.URL
	target, e := url.Parse("http://127.0.0.1:7836")
	if e != nil {
		return nil, e
	}
	u.Scheme = target.Scheme
	u.Host = target.Host
	copy.URL = &u
	copy.Host = u.Host
	return http.DefaultTransport.RoundTrip(copy)
}
