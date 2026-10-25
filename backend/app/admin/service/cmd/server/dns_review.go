//go:build development && m402_review

package main

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"

	"cdn-go/pkg/dnsprovider"
)

// Explicitly opt-in review binary: use the native adapter against a loopback
// protocol fixture. This file is absent from every normal production build.
func init() {
	dnsProviderBuilder = func(c dnsprovider.Config) (dnsprovider.Provider, error) {
		u, e := url.Parse(os.Getenv("CDN_M402_DNS_STUB"))
		if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.RawQuery != "" || u.Path != "" {
			return nil, errors.New("invalid M402 loopback fixture")
		}
		if c.Provider != "cloudflare" || !strings.HasPrefix(c.Credentials["api_token"], "FAKE_M402_") {
			return nil, errors.New("M402 fixture accepts obvious fake credentials only")
		}
		c.HTTPClient = &http.Client{Transport: m402Transport{target: u}}
		return dnsprovider.New(c)
	}
}

type m402Transport struct{ target *url.URL }

func (t m402Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "api.cloudflare.com" {
		return nil, errors.New("unexpected M402 fixture destination")
	}
	copy := r.Clone(r.Context())
	u := *r.URL
	u.Scheme = t.target.Scheme
	u.Host = t.target.Host
	copy.URL = &u
	copy.Host = u.Host
	return http.DefaultTransport.RoundTrip(copy)
}
