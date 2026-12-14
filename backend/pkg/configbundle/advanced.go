package configbundle

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// SiteAdvancedCapability marks agents that render WebSocket, URL redirects,
// hotlink protection, header rewriting and site error pages. / M6-03 R2
const SiteAdvancedCapability = "site-advanced-v1"

// Limits shared by the master validation and the node runtime contract.
const (
	MaxSiteRedirects    = 50
	MaxSiteHeaders      = 20
	MaxSiteHotlinkHosts = 100
	MaxSiteErrorPage    = 64 << 10
)

// AdvancedOptions is the 高级设置 subset of §9.9 rendered on the node.
// nil keeps S6 bytes; every list is explicit (never null) when present.
type AdvancedOptions struct {
	WebSocket       bool           `json:"websocket"`
	Hotlink         *HotlinkPolicy `json:"hotlink,omitempty"`
	Redirects       []RedirectRule `json:"redirects"`
	RequestHeaders  []HeaderRule   `json:"request_headers"`
	ResponseHeaders []HeaderRule   `json:"response_headers"`
	ErrorPages      []ErrorPage    `json:"error_pages"`
}

// HotlinkPolicy checks the Referer host. ALLOW also admits the site's own
// domains; AllowEmpty decides requests without a Referer in both modes.
type HotlinkPolicy struct {
	Mode       string   `json:"mode"`
	Domains    []string `json:"domains"`
	AllowEmpty bool     `json:"allow_empty"`
}

// RedirectRule: Host is empty, "host" or "host:port"; Pattern is a regular
// expression on the request path (empty matches all). First match wins.
type RedirectRule struct {
	Host     string `json:"host"`
	Pattern  string `json:"pattern"`
	Target   string `json:"target"`
	Code     int    `json:"code"`
	KeepPath bool   `json:"keep_path"`
}

// HeaderRule sets one header. Request header values may use the variables in
// HeaderVariables; response header values are literal.
type HeaderRule struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ErrorPage replaces the response body for one status ("404" or "50x").
type ErrorPage struct {
	Code string `json:"code"`
	HTML string `json:"html"`
}

// HeaderVariables are the only substitutions allowed in request header values.
var HeaderVariables = []string{"$client_ip", "$host", "$scheme", "$request_uri"}

var (
	headerName    = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	headerVar     = regexp.MustCompile(`\$[a-z_]+`)
	hotlinkDomain = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
)

// reservedHeaders are hop-by-hop or owned by the CDN chain.
var reservedHeaders = map[string]bool{
	"host": true, "connection": true, "upgrade": true, "content-length": true, "transfer-encoding": true,
	"keep-alive": true, "te": true, "trailer": true, "proxy-connection": true, "via": true,
	"x-cache-status": true, "strict-transport-security": true, "content-type": true, "set-cookie": true,
}

// ReservedHeader reports names that users may not rewrite.
func ReservedHeader(name string) bool {
	lower := strings.ToLower(name)
	return reservedHeaders[lower] || strings.HasPrefix(lower, "x-cdn-")
}

func printable(value string, limit int) bool {
	if len(value) > limit {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < 0x20 || value[i] > 0x7e {
			return false
		}
	}
	return true
}

func validHeaders(rules []HeaderRule, variables bool) bool {
	if rules == nil || len(rules) > MaxSiteHeaders {
		return false
	}
	seen := map[string]bool{}
	for _, h := range rules {
		lower := strings.ToLower(h.Name)
		if !headerName.MatchString(h.Name) || ReservedHeader(h.Name) || seen[lower] || !printable(h.Value, 1024) {
			return false
		}
		seen[lower] = true
		for _, v := range headerVar.FindAllString(h.Value, -1) {
			if !variables || !containsString(HeaderVariables, v) {
				return false
			}
		}
		if !variables && strings.Contains(h.Value, "$") {
			return false
		}
	}
	return true
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

// ValidHotlinkDomain accepts a lowercase host or a leftmost-label wildcard.
func ValidHotlinkDomain(d string) bool { return len(d) <= 253 && hotlinkDomain.MatchString(d) }

func validRedirect(r RedirectRule) bool {
	if r.Code != 301 && r.Code != 302 {
		return false
	}
	if r.Host != "" {
		host, port, found := strings.Cut(r.Host, ":")
		if !ValidHotlinkDomain(host) || strings.HasPrefix(host, "*.") {
			return false
		}
		if found {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
				return false
			}
		}
	}
	if !printable(r.Pattern, 512) {
		return false
	}
	if r.Pattern != "" {
		if _, err := regexp.Compile(r.Pattern); err != nil {
			return false
		}
	}
	return ValidRedirectTarget(r.Target)
}

// ValidRedirectTarget accepts an absolute http(s) URL without credentials or fragment.
func ValidRedirectTarget(target string) bool {
	if !printable(target, 2048) || strings.ContainsAny(target, " \"'\\") {
		return false
	}
	u, err := url.Parse(target)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil && u.Fragment == "" && !strings.Contains(target, "#")
}

// Validate is the shared master/agent contract for AdvancedOptions.
func (a AdvancedOptions) Validate() error {
	if a.Redirects == nil || len(a.Redirects) > MaxSiteRedirects || a.ErrorPages == nil {
		return ErrInvalid
	}
	for _, r := range a.Redirects {
		if !validRedirect(r) {
			return ErrInvalid
		}
	}
	if !validHeaders(a.RequestHeaders, true) || !validHeaders(a.ResponseHeaders, false) {
		return ErrInvalid
	}
	if h := a.Hotlink; h != nil {
		if (h.Mode != "ALLOW" && h.Mode != "DENY") || h.Domains == nil || len(h.Domains) > MaxSiteHotlinkHosts {
			return ErrInvalid
		}
		for _, d := range h.Domains {
			if !ValidHotlinkDomain(d) {
				return ErrInvalid
			}
		}
	}
	seen := map[string]bool{}
	for _, p := range a.ErrorPages {
		if (p.Code != "404" && p.Code != "50x") || seen[p.Code] || p.HTML == "" || len(p.HTML) > MaxSiteErrorPage {
			return ErrInvalid
		}
		seen[p.Code] = true
	}
	return nil
}

// ErrorPageCodes expands a page code to the HTTP statuses it covers.
func ErrorPageCodes(code string) []int {
	if code == "50x" {
		return []int{500, 502, 503, 504}
	}
	return []int{404}
}
