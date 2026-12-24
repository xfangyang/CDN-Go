package configbundle

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"cdn-go/pkg/l2policy"
)

type CachePolicy struct {
	Rules []CacheRule `json:"rules"`
}
type CacheRule struct {
	Scope       string        `json:"scope"`
	Value       string        `json:"value"`
	TTLSeconds  uint32        `json:"ttl_seconds"`
	IgnoreQuery bool          `json:"ignore_query"`
	Bypass      []CacheBypass `json:"bypass"`
	// Omitted when off so that rules without them stay readable by older Agents.
	Force      bool `json:"force,omitempty"`
	IgnoreVary bool `json:"ignore_vary,omitempty"`
	// Slice fetches and caches large files 1 MiB at a time. / R-SITE-06
	Slice bool `json:"slice,omitempty"`
}
type CacheBypass struct {
	Field   string `json:"field"`
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
}

// This deliberately small signed runtime sub-contract is extended by M6 with
// the full site policy. It never exposes arbitrary Nginx variables. / M4-06.
var cacheVariableNames = map[string]bool{
	"request_method": true, "request_uri": true, "uri": true, "host": true,
	"scheme": true, "remote_addr": true, "http_user_agent": true,
	"http_referer": true, "http_cookie": true, "http_authorization": true,
}
var cacheArgName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// ValidateCachePattern accepts a portable ASCII regular-expression subset for
// Go RE2 and PCRE UTF-8 matching: ordinary groups/classes/repetition/alternation,
// with only escaped punctuation (no engine-specific (?...) or letter escapes).
// Inputs with control characters never match, making $ end behavior identical.
func ValidateCachePattern(pattern string) error {
	if pattern == "" || !utf8.ValidString(pattern) || strings.Contains(pattern, "(?") {
		return ErrInvalid
	}
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		if c < 32 || c > 126 {
			return ErrInvalid
		}
		if c == '\\' {
			i++
			if i >= len(pattern) || !strings.ContainsRune(`\.^$*+?{}[]()|/-`, rune(pattern[i])) {
				return ErrInvalid
			}
		}
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return ErrInvalid
	}
	return nil
}

func (v CachePolicy) Validate() error {
	if v.Rules == nil {
		return ErrInvalid
	}
	for _, rule := range v.Rules {
		if rule.TTLSeconds == 0 || rule.Bypass == nil {
			return ErrInvalid
		}
		switch rule.Scope {
		case "ALL", "HOME":
			if rule.Value != "" {
				return ErrInvalid
			}
		case "PATH":
			if !validCachePath(rule.Value) {
				return ErrInvalid
			}
		case "DIRECTORY":
			if !validCachePath(rule.Value) || !strings.HasSuffix(rule.Value, "/") {
				return ErrInvalid
			}
		case "SUFFIX":
			if len(rule.Value) < 2 || rule.Value[0] != '.' || strings.ContainsAny(rule.Value, "/\\?\r\n\t #") {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
		for _, bypass := range rule.Bypass {
			if ValidateCachePattern(bypass.Pattern) != nil {
				return ErrInvalid
			}
			switch bypass.Field {
			case "REQUEST_URI", "URI", "IP", "PROTOCOL", "HOST":
				if bypass.Name != "" {
					return ErrInvalid
				}
			case "ARG":
				if !cacheArgName.MatchString(bypass.Name) {
					return ErrInvalid
				}
			case "VARIABLE":
				if !cacheVariableNames[bypass.Name] {
					return ErrInvalid
				}
			default:
				return ErrInvalid
			}
		}
	}
	return nil
}

func validCachePath(value string) bool {
	return value != "" && value[0] == '/' && utf8.ValidString(value) && !strings.ContainsAny(value, "?\r\n\x00#")
}

// CacheRequest separates the original URI from the server's normalized URI;
// routing identity always uses RawURI, while URI scopes use the supplied URI.
type CacheRequest struct {
	Method    string
	Scheme    string
	Host      string
	Port      int
	RawURI    string
	URI       string
	ClientIP  string
	Args      map[string][]string
	Variables map[string]string
}
type CacheDecision struct {
	Eligible  bool
	RuleIndex int
	CacheKey  string
}

func portableMatch(pattern, value string) (bool, error) {
	if !utf8.ValidString(value) || strings.IndexFunc(value, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
		return false, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false, err
	}
	return re.MatchString(value), nil
}

// DecideCache uses exactly the first matching positive rule, then checks its
// request bypasses. A bypass never resumes scanning later rules. / U-065.
func DecideCache(policy CachePolicy, request CacheRequest) (CacheDecision, error) {
	out := CacheDecision{RuleIndex: -1}
	if policy.Validate() != nil || !validCachePath(request.URI) {
		return out, ErrInvalid
	}
	if _, err := l2policy.URLIdentity(request.Scheme, request.Host, request.Port, request.RawURI); err != nil {
		return out, ErrInvalid
	}
	if request.Method != "GET" && request.Method != "HEAD" {
		return out, nil
	}
	host, err := l2policy.CanonicalHost(request.Host)
	if err != nil {
		return out, ErrInvalid
	}
	for index, rule := range policy.Rules {
		matches := rule.Scope == "ALL" || rule.Scope == "HOME" && request.URI == "/" || rule.Scope == "PATH" && request.URI == rule.Value || rule.Scope == "DIRECTORY" && strings.HasPrefix(request.URI, rule.Value) || rule.Scope == "SUFFIX" && strings.HasSuffix(request.URI, rule.Value)
		if !matches {
			continue
		}
		out.RuleIndex = index
		for _, bypass := range rule.Bypass {
			var values []string
			switch bypass.Field {
			case "REQUEST_URI":
				values = []string{request.RawURI}
			case "URI":
				values = []string{request.URI}
			case "IP":
				values = []string{request.ClientIP}
			case "PROTOCOL":
				values = []string{request.Scheme}
			case "HOST":
				values = []string{host}
			case "ARG":
				values = request.Args[bypass.Name]
			case "VARIABLE":
				values = []string{request.Variables[bypass.Name]}
			}
			for _, value := range values {
				matched, matchErr := portableMatch(bypass.Pattern, value)
				if matchErr != nil {
					return out, matchErr
				}
				if matched {
					return out, nil
				}
			}
		}
		uri := request.RawURI
		if rule.IgnoreQuery {
			uri, _, _ = strings.Cut(uri, "?")
		}
		out.CacheKey, err = l2policy.URLIdentity(request.Scheme, host, request.Port, uri)
		if err != nil {
			return out, err
		}
		out.Eligible = true
		return out, nil
	}
	return out, nil
}

// UseL2 runs after security/permission checks. Local HITs do not proxy at all;
// response cacheability cannot retrospectively alter this request decision.
func UseL2(mode string, decision CacheDecision, needsProxy, localHit bool) (bool, error) {
	if mode != "GLOBAL" && mode != "CACHE_ONLY" {
		return false, ErrInvalid
	}
	return needsProxy && !localHit && (mode == "GLOBAL" || decision.Eligible), nil
}
