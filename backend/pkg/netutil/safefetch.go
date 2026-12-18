package netutil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// ErrFetchTooLarge is returned when the response is longer than the allowed size.
var ErrFetchTooLarge = errors.New("response is too large")

// SafeFetcher downloads a document from an address a user typed, without letting that address reach
// the internal network (§3 SSRF 防护). Every connection, including the ones of redirects, resolves the
// host itself and refuses a blocked address, and dials the address it checked, so a host that answers
// with an internal address on a later lookup is refused too. Cookies and credentials are never sent.
type SafeFetcher struct {
	// Blocked reports whether an address may not be dialled; nil uses IsBlockedIPAddr.
	Blocked func(net.IP) bool
	Timeout time.Duration
	// MaxRedirects is the number of redirects followed; 0 means 3.
	MaxRedirects int
}

func (f SafeFetcher) blocked(ip net.IP) bool {
	if f.Blocked != nil {
		return f.Blocked(ip)
	}
	return IsBlockedIPAddr(ip)
}

func (f SafeFetcher) dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	var candidates []net.IP
	if ip := net.ParseIP(host); ip != nil {
		candidates = []net.IP{ip}
	} else {
		found, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("resolve host %q failed: %w", host, err)
		}
		for _, item := range found {
			candidates = append(candidates, item.IP)
		}
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("host %q has no address", host)
	}
	// One internal address among the answers is enough to refuse the host.
	for _, ip := range candidates {
		if f.blocked(ip) {
			return nil, fmt.Errorf("host %q resolves to a blocked address", host)
		}
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	var last error
	for _, ip := range candidates {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

// Get reads the body of rawURL, at most max bytes. Only http and https addresses are accepted.
func (f SafeFetcher) Get(ctx context.Context, rawURL string, max int64) ([]byte, error) {
	if _, err := ValidateURL(rawURL); err != nil {
		return nil, err
	}
	timeout := f.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	redirects := f.MaxRedirects
	if redirects <= 0 {
		redirects = 3
	}
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: f.dial, DisableKeepAlives: true, Proxy: nil,
			TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: timeout,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > redirects {
				return errors.New("too many redirects")
			}
			if _, err := ValidateURL(req.URL.String()); err != nil {
				return fmt.Errorf("redirect to an invalid address: %w", err)
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "cdn-go-waf-subscription")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	if resp.ContentLength > max {
		return nil, ErrFetchTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > max {
		return nil, ErrFetchTooLarge
	}
	return body, nil
}
