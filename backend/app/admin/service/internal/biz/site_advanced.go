package biz

import (
	"slices"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"
)

// DefaultSiteAdvanced is copied into new sites: origin requests carry the
// visitor IP in X-Real-IP. / §9.9 高级设置 (回源请求头默认带 X-Real-IP)
func DefaultSiteAdvanced() configbundle.AdvancedOptions {
	return configbundle.AdvancedOptions{Redirects: []configbundle.RedirectRule{},
		RequestHeaders:  []configbundle.HeaderRule{{Name: "X-Real-IP", Value: "$client_ip"}},
		ResponseHeaders: []configbundle.HeaderRule{}, ErrorPages: []configbundle.ErrorPage{}}
}

// EmptySiteAdvanced is what sites saved before R2 run with.
func EmptySiteAdvanced() configbundle.AdvancedOptions {
	return configbundle.AdvancedOptions{Redirects: []configbundle.RedirectRule{},
		RequestHeaders: []configbundle.HeaderRule{}, ResponseHeaders: []configbundle.HeaderRule{}, ErrorPages: []configbundle.ErrorPage{}}
}

// SiteAdvancedIsEmpty reports options that need no node rendering.
func SiteAdvancedIsEmpty(a configbundle.AdvancedOptions) bool {
	return !a.WebSocket && a.Hotlink == nil && len(a.Redirects) == 0 && len(a.RequestHeaders) == 0 &&
		len(a.ResponseHeaders) == 0 && len(a.ErrorPages) == 0
}

func headers(in []*pb.SiteHeader, variables bool) ([]configbundle.HeaderRule, error) {
	out := make([]configbundle.HeaderRule, 0, len(in))
	for _, h := range in {
		out = append(out, configbundle.HeaderRule{Name: strings.TrimSpace(h.GetName()), Value: h.GetValue()})
	}
	probe := EmptySiteAdvanced()
	if variables {
		probe.RequestHeaders = out
	} else {
		probe.ResponseHeaders = out
	}
	if probe.Validate() != nil {
		return nil, SiteError("INVALID_HEADER")
	}
	return out, nil
}

// NormalizeSiteAdvanced validates the 高级设置 tab. nil keeps the defaults.
// websocketAllowed is the package's WebSocket feature. / §9.9, R-PKG-17
func NormalizeSiteAdvanced(in *pb.SiteAdvanced, websocketAllowed bool) (configbundle.AdvancedOptions, error) {
	if in == nil {
		return DefaultSiteAdvanced(), nil
	}
	out := EmptySiteAdvanced()
	if in.GetWebsocket() && !websocketAllowed {
		return out, SiteError("WEBSOCKET_NOT_ALLOWED")
	}
	out.WebSocket = in.GetWebsocket()
	if h := in.GetHotlink(); h != nil {
		mode := map[pb.SiteHotlinkMode]string{pb.SiteHotlinkMode_SITE_HOTLINK_MODE_ALLOW: "ALLOW", pb.SiteHotlinkMode_SITE_HOTLINK_MODE_DENY: "DENY"}[h.GetMode()]
		policy := &configbundle.HotlinkPolicy{Mode: mode, Domains: []string{}, AllowEmpty: h.GetAllowEmpty()}
		for _, raw := range h.GetDomains() {
			d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
			if d == "" || slices.Contains(policy.Domains, d) {
				continue
			}
			if !configbundle.ValidHotlinkDomain(d) {
				return out, SiteError("INVALID_HOTLINK")
			}
			policy.Domains = append(policy.Domains, d)
		}
		probe := EmptySiteAdvanced()
		probe.Hotlink = policy
		if probe.Validate() != nil {
			return out, SiteError("INVALID_HOTLINK")
		}
		out.Hotlink = policy
	}
	for _, r := range in.GetRedirects() {
		out.Redirects = append(out.Redirects, configbundle.RedirectRule{Host: strings.ToLower(strings.TrimSpace(r.GetHost())),
			Pattern: r.GetPattern(), Target: strings.TrimSpace(r.GetTarget()), Code: int(r.GetCode()), KeepPath: r.GetKeepPath()})
	}
	probe := EmptySiteAdvanced()
	probe.Redirects = out.Redirects
	if probe.Validate() != nil {
		return out, SiteError("INVALID_REDIRECT")
	}
	var err error
	if out.RequestHeaders, err = headers(in.GetRequestHeaders(), true); err != nil {
		return out, err
	}
	if out.ResponseHeaders, err = headers(in.GetResponseHeaders(), false); err != nil {
		return out, err
	}
	for _, p := range in.GetErrorPages() {
		out.ErrorPages = append(out.ErrorPages, configbundle.ErrorPage{Code: p.GetCode(), HTML: p.GetHtml()})
	}
	slices.SortFunc(out.ErrorPages, func(a, b configbundle.ErrorPage) int { return strings.Compare(a.Code, b.Code) })
	probe = EmptySiteAdvanced()
	probe.ErrorPages = out.ErrorPages
	if probe.Validate() != nil {
		return out, SiteError("INVALID_ERROR_PAGE")
	}
	return out, nil
}

// SiteAdvancedDTO converts stored settings back to the API shape.
func SiteAdvancedDTO(a configbundle.AdvancedOptions) *pb.SiteAdvanced {
	out := &pb.SiteAdvanced{Websocket: a.WebSocket}
	if h := a.Hotlink; h != nil {
		mode := pb.SiteHotlinkMode_SITE_HOTLINK_MODE_ALLOW
		if h.Mode == "DENY" {
			mode = pb.SiteHotlinkMode_SITE_HOTLINK_MODE_DENY
		}
		out.Hotlink = &pb.SiteHotlink{Mode: mode, Domains: slices.Clone(h.Domains), AllowEmpty: h.AllowEmpty}
	}
	for _, r := range a.Redirects {
		out.Redirects = append(out.Redirects, &pb.SiteRedirect{Host: r.Host, Pattern: r.Pattern, Target: r.Target, Code: uint32(r.Code), KeepPath: r.KeepPath})
	}
	for _, h := range a.RequestHeaders {
		out.RequestHeaders = append(out.RequestHeaders, &pb.SiteHeader{Name: h.Name, Value: h.Value})
	}
	for _, h := range a.ResponseHeaders {
		out.ResponseHeaders = append(out.ResponseHeaders, &pb.SiteHeader{Name: h.Name, Value: h.Value})
	}
	for _, p := range a.ErrorPages {
		out.ErrorPages = append(out.ErrorPages, &pb.SiteErrorPage{Code: p.Code, Html: p.HTML})
	}
	return out
}
