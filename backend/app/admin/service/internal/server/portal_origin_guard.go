package server

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

type portalOrigins struct{ admin, user, httpsPort, httpPort, ssePath string }

func normalizePortalDomain(domain string) (string, error) {
	if strings.TrimSpace(domain) != domain || strings.ContainsAny(domain, "/\\:@?#%*\x00") {
		return "", fmt.Errorf("portal domain must be a hostname")
	}
	domain, err := idna.Lookup.ToASCII(strings.TrimSuffix(strings.ToLower(domain), "."))
	if err != nil || domain == "" || len(domain) > 253 || net.ParseIP(domain) != nil {
		return "", fmt.Errorf("portal domain must be a DNS hostname")
	}
	hasLetter := false
	for _, c := range domain {
		if c >= 'a' && c <= 'z' {
			hasLetter = true
		}
	}
	if !hasLetter {
		return "", fmt.Errorf("IP literals are not portal domains")
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", fmt.Errorf("invalid portal domain")
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return "", fmt.Errorf("invalid portal domain")
			}
		}
	}
	return domain, nil
}

func listenerPort(address string) (string, error) {
	_, port, err := net.SplitHostPort(address)
	n, e := strconv.Atoi(port)
	if err != nil || e != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("listener requires a TCP port from 1 to 65535")
	}
	return strconv.Itoa(n), nil
}

func requestPortalHost(authority, defaultPort string) (string, string, error) {
	if strings.ContainsAny(authority, "/\\@?#% \t\r\n") {
		return "", "", fmt.Errorf("invalid request authority")
	}
	host, port := authority, defaultPort
	if strings.Contains(authority, ":") {
		var err error
		host, port, err = net.SplitHostPort(authority)
		if err != nil {
			return "", "", err
		}
	}
	host, err := normalizePortalDomain(host)
	if err != nil {
		return "", "", err
	}
	n, err := strconv.Atoi(port)
	if err != nil || strconv.Itoa(n) != port {
		return "", "", fmt.Errorf("invalid request port")
	}
	return host, port, nil
}

func (o portalOrigins) guard(next http.Handler, redirect bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defaultPort, expectedPort := "443", o.httpsPort
		if redirect {
			defaultPort, expectedPort = "80", o.httpPort
		}
		host, port, err := requestPortalHost(r.Host, defaultPort)
		if err != nil || port != expectedPort || host != o.admin && host != o.user {
			portalNotFound(w, r)
			return
		}
		// Forwarded and X-Forwarded-* never establish a trusted portal origin. / R-SEC-01 仅实际 TLS 与原始 Host。
		if !redirect {
			if r.TLS == nil {
				portalNotFound(w, r)
				return
			}
			sni, e := normalizePortalDomain(r.TLS.ServerName)
			if e != nil || sni != host {
				portalNotFound(w, r)
				return
			}
		}
		path := strings.ToLower(r.URL.Path)
		for _, blocked := range []string{"/agent", "/monitor", "/debug"} {
			if path == blocked || strings.HasPrefix(path, blocked+"/") {
				portalNotFound(w, r)
				return
			}
		}
		adminPath := path == "/admin" || strings.HasPrefix(path, "/admin/") || path == "/api/admin" || strings.HasPrefix(path, "/api/admin/")
		if o.ssePath != "" && (path == strings.ToLower(o.ssePath) || strings.HasPrefix(path, strings.ToLower(o.ssePath)+"/")) {
			adminPath = true
		}
		if adminPath && host != o.admin || !adminPath && host != o.user {
			portalNotFound(w, r)
			return
		}
		if redirect {
			authority := host
			if o.httpsPort != "443" {
				authority = net.JoinHostPort(host, o.httpsPort)
			}
			target := &url.URL{Scheme: "https", Host: authority, Path: r.URL.Path, RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery}
			http.Redirect(w, r, target.String(), http.StatusPermanentRedirect)
			return
		}
		next.ServeHTTP(w, r)
	})
}
