package biz

import (
	"slices"
	"strconv"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"
)

// SiteWAFSettings is the "waf" section of the stored site settings: everything of the WAF tab
// except the selected rule libraries, which are rows of cdn_site_waf_library so the database can
// refuse to delete a library in use. / §9.14, R-WAF-01, M7-10
type SiteWAFSettings struct {
	Enabled bool `json:"enabled,omitempty"`
	// Module id to disabled, observe or protect; a module left out protects.
	Modules map[string]string `json:"modules,omitempty"`
	Allow   []WAFRule         `json:"allow,omitempty"`
	AutoBan *WAFAutoBan       `json:"auto_ban,omitempty"`
}

// Zero reports whether the tab holds nothing: no switch, no module setting, no allow rule and no
// automatic ban.
func (s SiteWAFSettings) Zero() bool {
	return !s.Enabled && len(s.Modules) == 0 && len(s.Allow) == 0 && s.AutoBan == nil
}

// SiteWAFNotAllowed is the refusal when a site without the package's WAF permission turns the WAF
// on. / R-WAF-02
const SiteWAFNotAllowed = "WAF_NOT_ALLOWED"

// NormalizeSiteWAF validates the WAF tab and returns what is stored plus the selected libraries
// in order. A missing tab means nothing is configured. Whether the package allows the WAF and
// whether the libraries may be used by this owner are checked where the database is at hand.
// / §9.14, R-WAF-01
func NormalizeSiteWAF(in *pb.SiteWaf) (SiteWAFSettings, []uint64, error) {
	if in == nil {
		return SiteWAFSettings{}, nil, nil
	}
	out := SiteWAFSettings{Enabled: in.GetEnabled()}
	for module, mode := range in.GetModules() {
		if !slices.Contains(configbundle.WAFModules, module) || !slices.Contains(configbundle.WAFModes, mode) {
			return out, nil, SiteError("INVALID_WAF")
		}
		if out.Modules == nil {
			out.Modules = map[string]string{}
		}
		out.Modules[module] = mode
	}
	ids := []uint64{}
	for _, id := range in.GetLibraryIds() {
		if id == 0 || slices.Contains(ids, id) {
			return out, nil, SiteError("INVALID_WAF")
		}
		ids = append(ids, id)
	}
	if len(ids) > WAFMaxSiteLibraries {
		return out, nil, SiteError("INVALID_WAF")
	}
	if len(in.GetAllow()) > 0 {
		rules, err := ValidateWAFRules(WAFRulesFromPB(in.GetAllow()), WAFMaxSiteAllow, true)
		if err != nil {
			return out, nil, err
		}
		for _, rule := range rules {
			if rule.Action != "pass" {
				return out, nil, SiteError("INVALID_WAF")
			}
		}
		out.Allow = rules
	}
	if in.GetAutoBanEnabled() || in.GetAutoBanWindowSeconds() != 0 || in.GetAutoBanThreshold() != 0 || in.GetAutoBanSeconds() != 0 {
		ban := DefaultWAFAutoBan()
		ban.Enabled = in.GetAutoBanEnabled()
		if v := in.GetAutoBanWindowSeconds(); v != 0 {
			ban.WindowSeconds = int(v)
		}
		if v := in.GetAutoBanThreshold(); v != 0 {
			ban.Threshold = int(v)
		}
		if v := in.GetAutoBanSeconds(); v != 0 {
			ban.BanSeconds = int(v)
		}
		if err := ValidateWAFAutoBan(ban); err != nil {
			return out, nil, err
		}
		out.AutoBan = &ban
	}
	return out, ids, nil
}

// SiteWAFDTO is the tab as the portals read it; nil when nothing is configured.
func SiteWAFDTO(s SiteWAFSettings, ids []uint64) *pb.SiteWaf {
	if s.Zero() && len(ids) == 0 {
		return nil
	}
	out := &pb.SiteWaf{Enabled: s.Enabled, Modules: map[string]string{}, LibraryIds: append([]uint64{}, ids...), Allow: WAFRulesToPB(s.Allow)}
	for module, mode := range s.Modules {
		out.Modules[module] = mode
	}
	if s.AutoBan != nil {
		out.AutoBanEnabled, out.AutoBanWindowSeconds = s.AutoBan.Enabled, uint32(s.AutoBan.WindowSeconds)
		out.AutoBanThreshold, out.AutoBanSeconds = uint32(s.AutoBan.Threshold), uint32(s.AutoBan.BanSeconds)
	}
	return out
}

// SiteWAFPolicy is what the node receives for a site: nil unless the WAF is on and the package
// still allows it, so a package that lost the permission is never projected as protected by a
// switch it can no longer use. / R-WAF-02
func SiteWAFPolicy(s SiteWAFSettings, ids []uint64, packageAllows bool) *configbundle.WAFPolicy {
	if !s.Enabled || !packageAllows {
		return nil
	}
	out := &configbundle.WAFPolicy{Enabled: true, Modules: map[string]string{}, Allow: s.Allow, AutoBan: s.AutoBan}
	for module, mode := range s.Modules {
		out.Modules[module] = mode
	}
	if len(out.Modules) == 0 {
		out.Modules = nil
	}
	for _, id := range ids {
		out.Libraries = append(out.Libraries, strconv.FormatUint(id, 10))
	}
	return out
}

// WAFRulesFromPB reads rules as the portals send them.
func WAFRulesFromPB(in []*pb.WafRule) []WAFRule {
	out := make([]WAFRule, 0, len(in))
	for _, item := range in {
		enable := item.GetEnable()
		rule := WAFRule{ID: item.GetId(), Name: item.GetName(), Enable: &enable, Action: item.GetAction(),
			ActionConfig: WAFActionConfig{Status: int(item.GetActionConfig().GetStatus()), Location: item.GetActionConfig().GetLocation()}}
		for _, g := range item.GetMatcherGroups() {
			group := WAFGroup{}
			for _, c := range g.GetMatcher() {
				group.Matcher = append(group.Matcher, WAFCondition{Field: c.GetField(), Key: c.GetKey(), Op: c.GetOp(),
					Value: slices.Clone(c.GetValue()), Transform: slices.Clone(c.GetTransform())})
			}
			rule.MatcherGroups = append(rule.MatcherGroups, group)
		}
		out = append(out, rule)
	}
	return out
}

// WAFRulesToPB writes rules for the portals; the source is MANUAL (a site's own rules).
func WAFRulesToPB(rules []WAFRule) []*pb.WafRule {
	out := make([]*pb.WafRule, 0, len(rules))
	for _, rule := range rules {
		item := &pb.WafRule{Id: rule.ID, Name: rule.Name, Enable: rule.Enabled(), Action: rule.Action, Source: WAFSourceManual,
			ActionConfig: &pb.WafActionConfig{Status: uint32(rule.ActionConfig.Status), Location: rule.ActionConfig.Location}}
		for _, g := range rule.MatcherGroups {
			group := &pb.WafGroup{}
			for _, c := range g.Matcher {
				group.Matcher = append(group.Matcher, &pb.WafCondition{Field: c.Field, Key: c.Key, Op: c.Op, Value: slices.Clone(c.Value),
					Transform: slices.Clone(c.Transform)})
			}
			item.MatcherGroups = append(item.MatcherGroups, group)
		}
		out = append(out, item)
	}
	return out
}
