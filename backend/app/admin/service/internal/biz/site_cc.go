package biz

import (
	"slices"
	"strconv"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/firewallsetting"
)

// SiteCCException is a custom rule of the site's CC tab. Action is ALLOW, BLOCK or the
// type of a challenge that is shown to the matching clients. / §9.12
type SiteCCException struct {
	Name       string        `json:"name,omitempty"`
	Conditions []CCCondition `json:"conditions"`
	Action     string        `json:"action"`
}

// SiteCCSettings is the "cc" section of the stored site settings: everything of the CC tab
// except the references to rule groups, which are columns of the site so the database can
// refuse to delete a group in use. / R-CC-05, M7-05
type SiteCCSettings struct {
	SwitchEnabled    bool              `json:"switch_enabled,omitempty"`
	SwitchQPS        int               `json:"switch_qps,omitempty"`
	Exceptions       []SiteCCException `json:"exceptions,omitempty"`
	Crawler          string            `json:"crawler,omitempty"`
	Whitelist        []string          `json:"whitelist,omitempty"`
	Blacklist        []string          `json:"blacklist,omitempty"`
	BanSeconds       int               `json:"ban_seconds,omitempty"`
	WhitelistSeconds int               `json:"whitelist_seconds,omitempty"`
	BlockMode        string            `json:"block_mode,omitempty"`
	CookieDomain     string            `json:"cookie_domain,omitempty"`
}

// SiteCCChallengeActions are the exception actions that show a challenge (the filter types
// that need no parameters beyond the defaults below).
var SiteCCChallengeActions = []string{"JS", "SHIELD5", "CLICK", "CLICK_SIMPLE", "SLIDE", "SLIDE_SIMPLE", "CAPTCHA", "ROTATE"}

func siteCCInvalid(reason, message string) error { return ccInvalid(reason, message) }

// SiteCCRefs are the rule groups a site refers to; 0 means none.
type SiteCCRefs struct{ Group, SwitchGroup uint64 }

// NormalizeSiteCC validates the CC tab. A request without a group turns CC off and drops the
// rest of the tab, which would have nothing to act on. / §9.12, R-CC-03, R-CC-04
func NormalizeSiteCC(in *pb.SiteCC) (SiteCCSettings, SiteCCRefs, error) {
	if in == nil || in.GetGroupId() == 0 {
		return SiteCCSettings{}, SiteCCRefs{}, nil
	}
	out := SiteCCSettings{Crawler: in.GetCrawler(), BlockMode: in.GetBlockMode(), CookieDomain: strings.ToLower(strings.TrimSpace(in.GetCookieDomain()))}
	refs := SiteCCRefs{Group: in.GetGroupId()}
	if in.GetSwitchEnabled() {
		qps := in.GetSwitchQps()
		if qps < 1 || qps > 1_000_000 || in.GetSwitchGroupId() == 0 {
			return out, refs, siteCCInvalid("SWITCH_INVALID", "自动切换需要 1～1000000 的每秒请求数和目标规则组")
		}
		out.SwitchEnabled, out.SwitchQPS, refs.SwitchGroup = true, int(qps), in.GetSwitchGroupId()
	}
	if out.Crawler != "" && out.Crawler != "ALLOW" && out.Crawler != "BLOCK" {
		return out, refs, siteCCInvalid("CRAWLER_INVALID", "搜索引擎爬虫只能是不处理、放行或拦截")
	}
	if out.BlockMode != "" && out.BlockMode != "PAGE" && out.BlockMode != "DROP" {
		return out, refs, siteCCInvalid("BLOCK_MODE_INVALID", "拉黑方式只能是拦截页或丢弃连接")
	}
	if ban := in.GetBanSeconds(); ban != 0 {
		if ban > 2_592_000 {
			return out, refs, siteCCInvalid("BAN_SECONDS_INVALID", "黑名单时间为 1～2592000 秒")
		}
		out.BanSeconds = int(ban)
	}
	if white := in.GetWhitelistSeconds(); white != 0 {
		if white < configbundle.MinCookieSeconds || white > configbundle.MaxCookieSeconds {
			return out, refs, siteCCInvalid("WHITELIST_SECONDS_INVALID", "白名单时间为 600～604800 秒")
		}
		out.WhitelistSeconds = int(white)
	}
	if out.CookieDomain != "" && !configbundle.ValidCookieDomain(out.CookieDomain) {
		return out, refs, siteCCInvalid("COOKIE_DOMAIN_INVALID", "Cookie 域名格式不正确")
	}
	var err error
	if out.Whitelist, err = siteCCList(in.GetWhitelist(), "白名单"); err != nil {
		return out, refs, err
	}
	if out.Blacklist, err = siteCCList(in.GetBlacklist(), "黑名单"); err != nil {
		return out, refs, err
	}
	if len(in.GetExceptions()) > configbundle.MaxCCExceptions {
		return out, refs, siteCCInvalid("EXCEPTIONS_LIMIT", "例外规则最多 100 条")
	}
	for i, e := range in.GetExceptions() {
		action := e.GetAction()
		if action != "ALLOW" && action != "BLOCK" && !slices.Contains(SiteCCChallengeActions, action) {
			return out, refs, siteCCInvalid("EXCEPTION_ACTION", "第 "+strconv.Itoa(i+1)+" 条例外规则的动作无效")
		}
		conditions := make([]CCCondition, 0, len(e.GetConditions()))
		for _, c := range e.GetConditions() {
			conditions = append(conditions, CCCondition{Field: c.GetField(), Key: c.GetKey(), Op: c.GetOp(), Values: c.GetValues()})
		}
		conditions, err = ValidateCCConditions(conditions)
		if err != nil {
			return out, refs, err
		}
		name := strings.TrimSpace(e.GetName())
		if len([]rune(name)) > CCNameMaxRunes {
			return out, refs, siteCCInvalid("EXCEPTION_NAME", "例外规则名称不超过 64 个字符")
		}
		out.Exceptions = append(out.Exceptions, SiteCCException{Name: name, Conditions: conditions, Action: action})
	}
	return out, refs, nil
}

// siteCCList parses one address list (an address or range each, comments allowed in the
// global form but not here: the tab sends clean entries).
func siteCCList(in []string, label string) ([]string, error) {
	if len(in) > configbundle.MaxSiteIPList {
		return nil, siteCCInvalid("LIST_LIMIT", label+"最多 "+strconv.Itoa(configbundle.MaxSiteIPList)+" 条")
	}
	out, err := firewallsetting.ParseList(strings.Join(in, "\n"))
	if err != nil || len(out) != len(in) {
		return nil, siteCCInvalid("LIST_INVALID", label+"里有无效或重复的地址")
	}
	return out, nil
}

// SiteCCDTO is the tab as the portals read it.
func SiteCCDTO(s SiteCCSettings, refs SiteCCRefs) *pb.SiteCC {
	if refs.Group == 0 {
		return nil
	}
	out := &pb.SiteCC{GroupId: refs.Group, SwitchEnabled: s.SwitchEnabled, SwitchQps: uint32(s.SwitchQPS), SwitchGroupId: refs.SwitchGroup,
		Crawler: s.Crawler, Whitelist: append([]string{}, s.Whitelist...), Blacklist: append([]string{}, s.Blacklist...),
		BanSeconds: uint32(s.BanSeconds), WhitelistSeconds: uint32(s.WhitelistSeconds), BlockMode: s.BlockMode, CookieDomain: s.CookieDomain}
	for _, e := range s.Exceptions {
		item := &pb.SiteCCException{Name: e.Name, Action: e.Action}
		for _, c := range e.Conditions {
			item.Conditions = append(item.Conditions, &pb.CcCondition{Field: c.Field, Key: c.Key, Op: c.Op, Values: append([]string{}, c.Values...)})
		}
		out.Exceptions = append(out.Exceptions, item)
	}
	return out
}

// SiteCCKeyAAD binds a site's sealed CC key to the site. / R-CC-03
func SiteCCKeyAAD(id uint64) string { return "master:site-cc:" + strconv.FormatUint(id, 10) + ":key" }
