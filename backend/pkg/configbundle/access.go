package configbundle

import (
	"regexp"
	"slices"
	"strings"

	"cdn-go/pkg/firewallsetting"
)

// SiteAccessControlCapability marks agents that run a site's ACL and CC rules in
// Lua. A bundle that carries either needs it, so an older node is refused at publish
// time instead of silently serving the site unprotected. / M7-02, R-CC-07
const SiteAccessControlCapability = "site-access-control-v1"

// Limits shared by the master validation and the node runtime contract.
const (
	MaxACLRules = 10000
	MaxCCRules  = 10000
	// MaxSiteIPList is how many addresses or ranges a site's own white or black list holds; the
	// spec leaves the limit to the resource configuration, this is the node's hard ceiling. / M7-05
	MaxSiteIPList     = 1000
	MaxCCExceptions   = 100
	MaxConditions     = 20
	MaxConditionValue = 100
	MinCCKeyBytes     = 32
	MinCookieSeconds  = 600
	MaxCookieSeconds  = 604800
)

// Condition is one "且" member of an ACL rule or a CC matcher. Same fields and
// operators as biz.CCCondition; values are already normalised by the master.
type Condition struct {
	Field  string   `json:"field"`
	Key    string   `json:"key,omitempty"`
	Op     string   `json:"op"`
	Values []string `json:"values,omitempty"`
}

// ACLRule is matched in order; the first match decides. / R-ACL-01
type ACLRule struct {
	Conditions []Condition `json:"conditions"`
	Action     string      `json:"action"`
}

// ACLPolicy is the ACL a site refers to. A request that matches no rule gets
// DefaultAction; DENY answers 403. / R-ACL-01
type ACLPolicy struct {
	DefaultAction string    `json:"default_action"`
	Rules         []ACLRule `json:"rules"`
}

// CCFilterParams are the parameters the node reads; unused ones stay zero.
type CCFilterParams struct {
	WindowSeconds   int `json:"window_seconds"`
	AllowedFailures int `json:"allowed_failures,omitempty"`
	TotalThreshold  int `json:"total_threshold,omitempty"`
	URLThreshold    int `json:"url_threshold,omitempty"`
	// URL_AUTH only. Secret is the signing secret the node needs to check signatures; the
	// bundle travels signed over TLS like certificate private keys do. / §9.12, M7-03
	Mode           string `json:"mode,omitempty"`
	SignParam      string `json:"sign_param,omitempty"`
	TimeParam      string `json:"time_param,omitempty"`
	MaxSkewSeconds int    `json:"max_skew_seconds,omitempty"`
	MaxUses        int    `json:"max_uses,omitempty"`
	IPAuth         bool   `json:"ip_auth,omitempty"`
	Secret         string `json:"secret,omitempty"`
}

type CCFilter struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Params CCFilterParams `json:"params"`
}

type CCMatcher struct {
	Conditions []Condition `json:"conditions"`
}

// CCRule is one step of the site's rule group. / R-CC-01
type CCRule struct {
	ID        string    `json:"id"`
	Enabled   bool      `json:"enabled"`
	Matcher   CCMatcher `json:"matcher"`
	Filter1   CCFilter  `json:"filter1"`
	Filter2   *CCFilter `json:"filter2,omitempty"`
	Action    string    `json:"action"`
	MatchMode string    `json:"match_mode"`
}

type CCGroup struct {
	Rules []CCRule `json:"rules"`
}

// CCPolicy is a site's CC protection. Key signs cookies and challenge tokens and Digest
// changes with any setting, so editing the settings invalidates issued cookies. / R-CC-03
type CCPolicy struct {
	Key              string `json:"key"`
	Digest           string `json:"digest"`
	WhitelistSeconds int    `json:"whitelist_seconds"`
	CookieDomain     string `json:"cookie_domain,omitempty"`
	BlockMode        string `json:"block_mode,omitempty"`
	// BanSeconds is how long a banned client stays banned; zero means the global value. / R-CC-02
	BanSeconds int `json:"ban_seconds,omitempty"`
	// Crawler is how search engine crawlers are treated once the node has verified them
	// (R-CC-08): "" leaves them to the rules, ALLOW lets verified ones through, BLOCK refuses them.
	Crawler string `json:"crawler,omitempty"`
	// The site's own address lists (一行一个 IP 或网段): a whitelisted client skips the CC rules,
	// a blacklisted one is refused. / §9.12
	Whitelist []string `json:"whitelist,omitempty"`
	Blacklist []string `json:"blacklist,omitempty"`
	// Exceptions run before the rule group: 放行 or 拉黑 for whatever they match. Exceptions that
	// show a challenge are rules of the group instead. / §9.12
	Exceptions []CCException `json:"exceptions,omitempty"`
	// Switch is the 自动切换 to another rule group while the site's request rate is above QPS.
	Switch *CCSwitch `json:"switch,omitempty"`
	Group  CCGroup   `json:"group"`
}

// CCException is a custom rule that decides at once. / §9.12
type CCException struct {
	ID         string      `json:"id"`
	Conditions []Condition `json:"conditions"`
	Action     string      `json:"action"` // ALLOW or BLOCK
}

// CCSwitch swaps the rule group for five minutes when a node sees more than QPS requests of
// the site in one second, then goes back by itself. / §9.12
type CCSwitch struct {
	QPS   int     `json:"qps"`
	Group CCGroup `json:"group"`
}

var (
	conditionFields = []string{"ip", "host", "uri", "uri_path", "header", "unique_ua_count", "status_404_count", "method", "ua",
		"referer", "country", "asn", "province", "city", "isp", "http_version", "accept_language", "tls_fingerprint",
		"unique_tls_fingerprint_count"}
	conditionOps = []string{"eq", "ne", "gt", "contains", "not_contains", "prefix", "suffix", "regex", "not_regex", "exists",
		"not_exists", "in_cidr", "not_in_cidr"}
	countFields = []string{"unique_ua_count", "status_404_count", "unique_tls_fingerprint_count"}
	filterTypes = []string{"RATE", "JS", "SHIELD5", "CLICK", "CLICK_SIMPLE", "SLIDE", "SLIDE_SIMPLE", "CAPTCHA", "ROTATE",
		"REDIRECT302", "URL_AUTH"}
	cookieDomain = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
)

func validConditions(list []Condition, countAllowed bool) bool {
	if len(list) == 0 || len(list) > MaxConditions {
		return false
	}
	for _, c := range list {
		if !slices.Contains(conditionFields, c.Field) || !slices.Contains(conditionOps, c.Op) {
			return false
		}
		if !countAllowed && slices.Contains(countFields, c.Field) {
			return false
		}
		if c.Op == "exists" || c.Op == "not_exists" {
			continue
		}
		if len(c.Values) == 0 || len(c.Values) > MaxConditionValue {
			return false
		}
		for _, v := range c.Values {
			if v == "" || len(v) > 2048 {
				return false
			}
			if c.Op == "regex" || c.Op == "not_regex" {
				if _, err := regexp.Compile(v); err != nil {
					return false
				}
			}
		}
	}
	return true
}

// ValidCookieDomain says whether a shared cookie domain is well formed. / R-CC-04
func ValidCookieDomain(domain string) bool {
	return len(domain) <= 253 && cookieDomain.MatchString(domain)
}

// Validate is the shared master/agent contract for ACLPolicy. / R-ACL-02
func (a ACLPolicy) Validate() error {
	if (a.DefaultAction != "ALLOW" && a.DefaultAction != "DENY") || len(a.Rules) == 0 || len(a.Rules) > MaxACLRules {
		return ErrInvalid
	}
	for _, r := range a.Rules {
		if (r.Action != "ALLOW" && r.Action != "DENY") || !validConditions(r.Conditions, false) {
			return ErrInvalid
		}
	}
	return nil
}

var paramName = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)

// validURLAuth checks the URL_AUTH parameters, and that no other type carries them.
func (p CCFilterParams) validURLAuth(isURLAuth bool) bool {
	if !isURLAuth {
		return p.Mode == "" && p.SignParam == "" && p.TimeParam == "" && p.MaxSkewSeconds == 0 && p.MaxUses == 0 && !p.IPAuth &&
			p.Secret == ""
	}
	if (p.Mode != "A" && p.Mode != "B") || !paramName.MatchString(p.SignParam) || len(p.Secret) < 8 || len(p.Secret) > 128 ||
		p.MaxSkewSeconds < 1 || p.MaxSkewSeconds > 2_592_000 || p.MaxUses < 0 || p.MaxUses > 1_000_000 ||
		p.TotalThreshold != 0 || p.URLThreshold != 0 {
		return false
	}
	for i := 0; i < len(p.Secret); i++ {
		if p.Secret[i] <= ' ' || p.Secret[i] >= 0x7f {
			return false
		}
	}
	if p.Mode == "A" {
		return paramName.MatchString(p.TimeParam) && p.TimeParam != p.SignParam
	}
	return p.TimeParam == ""
}

func (f CCFilter) validate() bool {
	p := f.Params
	return p.validURLAuth(f.Type == "URL_AUTH") && validID(f.ID) && slices.Contains(filterTypes, f.Type) && p.WindowSeconds >= 1 && p.WindowSeconds <= 3600 &&
		p.AllowedFailures >= 0 && p.AllowedFailures <= 100 && p.TotalThreshold >= 0 && p.TotalThreshold <= 1_000_000_000 &&
		p.URLThreshold >= 0 && p.URLThreshold <= 1_000_000_000
}

// Validate is the shared master/agent contract for CCPolicy. / R-CC-03, R-CC-04
func (c CCPolicy) Validate() error {
	if len(c.Key) < MinCCKeyBytes || len(c.Key) > 256 || c.Digest == "" || len(c.Digest) > 128 ||
		(c.WhitelistSeconds != 0 && (c.WhitelistSeconds < MinCookieSeconds || c.WhitelistSeconds > MaxCookieSeconds)) ||
		(c.BlockMode != "" && c.BlockMode != "PAGE" && c.BlockMode != "DROP") || c.BanSeconds < 0 || c.BanSeconds > 2_592_000 ||
		(c.Crawler != "" && c.Crawler != "ALLOW" && c.Crawler != "BLOCK") ||
		(c.CookieDomain != "" && !ValidCookieDomain(c.CookieDomain)) {
		return ErrInvalid
	}
	for _, list := range [][]string{c.Whitelist, c.Blacklist} {
		if len(list) > MaxSiteIPList {
			return ErrInvalid
		}
		canonical, err := firewallsetting.ParseList(strings.Join(list, "\n"))
		if err != nil || len(canonical) != len(list) {
			return ErrInvalid
		}
	}
	if len(c.Exceptions) > MaxCCExceptions {
		return ErrInvalid
	}
	seenException := map[string]bool{}
	for _, e := range c.Exceptions {
		if !validID(e.ID) || seenException[e.ID] || (e.Action != "ALLOW" && e.Action != "BLOCK") || !validConditions(e.Conditions, true) {
			return ErrInvalid
		}
		seenException[e.ID] = true
	}
	if !c.Group.valid() {
		return ErrInvalid
	}
	if c.Switch != nil && (c.Switch.QPS < 1 || c.Switch.QPS > 1_000_000 || !c.Switch.Group.valid()) {
		return ErrInvalid
	}
	return nil
}

func (g CCGroup) valid() bool {
	if len(g.Rules) > MaxCCRules {
		return false
	}
	seen := map[string]bool{}
	for _, r := range g.Rules {
		if !validID(r.ID) || seen[r.ID] || (r.Action != "BLOCK" && r.Action != "LOG") ||
			(r.MatchMode != "STOP" && r.MatchMode != "CONTINUE") || !validConditions(r.Matcher.Conditions, true) ||
			!r.Filter1.validate() || (r.Filter2 != nil && (!r.Filter2.validate() || r.Filter2.ID == r.Filter1.ID)) {
			return false
		}
		seen[r.ID] = true
	}
	return true
}
