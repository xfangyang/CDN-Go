package configbundle

import (
	"encoding/json"
	"slices"

	"cdn-go/pkg/l2policy"
	"cdn-go/pkg/wafcore"
)

// WAFCapability marks agents that run a site's WAF section, the rule libraries and `firewall.waf`
// in Lua. A bundle that carries any of them needs it, so an older node is refused at publish time
// instead of serving the site unprotected. / M7-10, R-CC-07
const WAFCapability = "waf-v1"

// WAFLibinjectionCapability is reported only by nodes whose runtime has libinjection. A site whose
// SQL injection or XSS module is on needs it: the node cannot run those two checks without it.
const WAFLibinjectionCapability = "waf-libinjection-v1"

// Limits shared by the master validation and the node runtime contract. / §9.14
const (
	MaxWAFLibraries     = 2000
	MaxWAFSiteLibraries = 50
	MaxWAFSiteAllow     = 100
)

// WAFModules are the ten built-in modules in the order the node runs them (§9.14); the names are
// the keys of `site.waf.modules`.
var WAFModules = []string{"sqli", "xss", "file_upload", "file_include", "cmd_injection", "java_code", "java_deserialization",
	"php_code", "php_deserialization", "ssti"}

// WAFDetectorModules are the modules that call libinjection.
var WAFDetectorModules = []string{"sqli", "xss"}

// WAFModes are the modes of a built-in module. A module a site does not name runs in protect.
var WAFModes = []string{"disabled", "observe", "protect"}

// WAFPolicy is a site's WAF section: the switch, the mode of each built-in module, the rule
// libraries it selects (first runs first), its own allow rules and the automatic ban. / §9.14
type WAFPolicy struct {
	Enabled   bool              `json:"enabled"`
	Modules   map[string]string `json:"modules,omitempty"`
	Libraries []string          `json:"libraries,omitempty"`
	Allow     []wafcore.Rule    `json:"allow,omitempty"`
	AutoBan   *wafcore.AutoBan  `json:"auto_ban,omitempty"`
}

// WAFLibrary is a rule library as the node receives it: only enabled rules, in order. / §9.14
type WAFLibrary struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Rules []wafcore.Rule `json:"rules"`
}

// Validate is the shared master/agent contract for WAFPolicy. / R-WAF-01, R-WAF-03
func (p WAFPolicy) Validate() error {
	for module, mode := range p.Modules {
		if !slices.Contains(WAFModules, module) || !slices.Contains(WAFModes, mode) {
			return ErrInvalid
		}
	}
	if len(p.Libraries) > MaxWAFSiteLibraries {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, id := range p.Libraries {
		if !validID(id) || seen[id] {
			return ErrInvalid
		}
		seen[id] = true
	}
	if len(p.Allow) > MaxWAFSiteAllow {
		return ErrInvalid
	}
	if _, err := wafcore.ValidateRules(p.Allow, MaxWAFSiteAllow, false); err != nil {
		return ErrInvalid
	}
	for _, rule := range p.Allow {
		if rule.Action != "pass" {
			return ErrInvalid
		}
	}
	if p.AutoBan != nil && wafcore.ValidateAutoBan(*p.AutoBan) != nil {
		return ErrInvalid
	}
	return nil
}

// NeedsLibinjection reports whether the site runs SQL injection or XSS detection.
func (p WAFPolicy) NeedsLibinjection() bool {
	if !p.Enabled {
		return false
	}
	for _, module := range WAFDetectorModules {
		if p.Modules[module] != "disabled" {
			return true
		}
	}
	return false
}

// Validate is the shared master/agent contract for WAFLibrary.
func (l WAFLibrary) Validate() error {
	if !validID(l.ID) || len(l.Name) < 1 || len(l.Name) > 256 || l.Rules == nil {
		return ErrInvalid
	}
	if _, err := wafcore.ValidateRules(l.Rules, wafcore.SubscriptionRuleLimit, false); err != nil {
		return ErrInvalid
	}
	return nil
}

// ParseWAFLibrary reads one entry of the bundle's `waf_libraries`.
func ParseWAFLibrary(raw []byte) (WAFLibrary, error) {
	var out WAFLibrary
	if l2policy.StrictJSON(raw, &out) != nil || out.Validate() != nil {
		return WAFLibrary{}, ErrInvalid
	}
	return out, nil
}

// validateWAFLibraries checks the bundle's libraries against the sites that select them: each
// library once, and every selected library present.
func validateWAFLibraries(libraries []json.RawMessage, sites []HTTPSitePolicy) error {
	if len(libraries) > MaxWAFLibraries {
		return ErrInvalid
	}
	have := map[string]bool{}
	for _, raw := range libraries {
		library, err := ParseWAFLibrary(raw)
		if err != nil || have[library.ID] {
			return ErrInvalid
		}
		have[library.ID] = true
	}
	for _, site := range sites {
		if site.WAF == nil {
			continue
		}
		for _, id := range site.WAF.Libraries {
			if !have[id] {
				return ErrInvalid
			}
		}
	}
	return nil
}
