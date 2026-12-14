package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"

	"google.golang.org/protobuf/proto"
)

// siteDefaultProbe stands in for the origin servers a template never carries,
// so the template's other origin fields go through the normal validation.
const siteDefaultProbe = "192.0.2.1"

// SiteDefaultScopeName maps the API enum to the stored scope.
func SiteDefaultScopeName(s pb.SiteDefaultScope) (string, bool) {
	switch s {
	case pb.SiteDefaultScope_SITE_DEFAULT_SCOPE_GLOBAL:
		return "GLOBAL", true
	case pb.SiteDefaultScope_SITE_DEFAULT_SCOPE_AREA:
		return "AREA", true
	case pb.SiteDefaultScope_SITE_DEFAULT_SCOPE_USER:
		return "USER", true
	}
	return "", false
}

// SiteDefaultScopeValue is the inverse of SiteDefaultScopeName.
func SiteDefaultScopeValue(s string) pb.SiteDefaultScope {
	return map[string]pb.SiteDefaultScope{
		"GLOBAL": pb.SiteDefaultScope_SITE_DEFAULT_SCOPE_GLOBAL,
		"AREA":   pb.SiteDefaultScope_SITE_DEFAULT_SCOPE_AREA,
		"USER":   pb.SiteDefaultScope_SITE_DEFAULT_SCOPE_USER,
	}[s]
}

// BuiltinSiteDefaults is what a new site gets when no scope stores a template:
// the same values a site created without any template field has always had.
func BuiltinSiteDefaults() *pb.Site {
	origin := SiteOriginDTO(SiteOriginSettings{Protocol: "HTTP", HTTPPort: 80, HTTPSPort: 443, HostMode: "REQUEST_HOST", LoadMethod: "ROUND_ROBIN"})
	origin.Servers = nil
	enabled := true
	return &pb.Site{HttpEnabled: &enabled, HttpPorts: []uint32{80}, Origin: origin, CacheRules: []*pb.SiteCacheRule{},
		Https: SiteHTTPSDTO(DefaultSiteHTTPS()), Advanced: SiteAdvancedDTO(DefaultSiteAdvanced())}
}

// NormalizeSiteDefaults validates a 默认设置 template and keeps only the
// fields a template may carry: HTTP listener, origin options (no servers),
// cache rules, HSTS and HTTP/2, and the advanced tab. Force HTTPS and the
// HTTPS listener need a certificate, so they stay per site. / R-SITE-02
func NormalizeSiteDefaults(in *pb.Site, allowedPort func(int) bool) (*pb.Site, error) {
	if in == nil {
		return nil, SiteError("INVALID_REQUEST")
	}
	enabled := in.HttpEnabled == nil || in.GetHttpEnabled()
	httpPorts := make([]int, 0, len(in.HttpPorts))
	for _, p := range in.HttpPorts {
		httpPorts = append(httpPorts, int(p))
	}
	if enabled && len(httpPorts) == 0 {
		httpPorts = []int{80}
	}
	ports, err := ValidateSitePorts(SitePorts{HTTPEnabled: enabled, HTTPPorts: httpPorts}, allowedPort)
	if err != nil {
		return nil, err
	}
	origin := proto.Clone(in.GetOrigin()).(*pb.SiteOrigin)
	if origin == nil {
		origin = &pb.SiteOrigin{}
	}
	origin.Servers = []*pb.SiteOriginServer{{Address: siteDefaultProbe}}
	normalizedOrigin, err := NormalizeSiteOrigin(origin, false)
	if err != nil {
		return nil, err
	}
	cache, err := NormalizeSiteCache(in.CacheRules)
	if err != nil {
		return nil, err
	}
	var https *pb.SiteHTTPS
	if h := in.GetHttps(); h != nil {
		https = &pb.SiteHTTPS{Hsts: h.Hsts, Http2: h.Http2}
	}
	normalizedHTTPS, err := NormalizeSiteHTTPS(https, ports)
	if err != nil {
		return nil, err
	}
	// The package decides WebSocket when the template is copied.
	advanced, err := NormalizeSiteAdvanced(in.Advanced, true)
	if err != nil {
		return nil, err
	}
	accessLog, err := NormalizeSiteAccessLog(in.Advanced)
	if err != nil {
		return nil, err
	}
	advancedDTO := SiteAdvancedDTO(advanced)
	advancedDTO.AccessLog = SiteAccessLogDTO(accessLog)
	outOrigin := SiteOriginDTO(normalizedOrigin)
	outOrigin.Servers = nil
	outPorts := make([]uint32, 0, len(ports.HTTPPorts))
	for _, p := range ports.HTTPPorts {
		outPorts = append(outPorts, uint32(p))
	}
	return &pb.Site{HttpEnabled: &ports.HTTPEnabled, HttpPorts: outPorts, Origin: outOrigin,
		CacheRules: SiteCacheDTO(cache), Https: SiteHTTPSDTO(normalizedHTTPS), Advanced: advancedDTO}, nil
}

// ApplySiteDefaults returns a copy of a create request with every template
// field the request leaves unset taken from the template, so the new site
// owns a copy of the defaults. Fields the request sets always win. WebSocket
// from the template is dropped when the package does not allow it. / R-SITE-02
func ApplySiteDefaults(in, template *pb.Site, websocketAllowed bool) *pb.Site {
	out := proto.Clone(in).(*pb.Site)
	if template == nil {
		return out
	}
	if out.HttpEnabled == nil && len(out.HttpPorts) == 0 {
		out.HttpEnabled = template.HttpEnabled
		out.HttpPorts = append([]uint32(nil), template.HttpPorts...)
	}
	if t := template.GetOrigin(); t != nil {
		if out.Origin == nil {
			out.Origin = &pb.SiteOrigin{}
		}
		o := out.Origin
		if o.Protocol == nil {
			o.Protocol = t.Protocol
		}
		if o.HttpPort == nil {
			o.HttpPort = t.HttpPort
		}
		if o.HttpsPort == nil {
			o.HttpsPort = t.HttpsPort
		}
		if o.HostMode == nil {
			o.HostMode, o.FixedHost = t.HostMode, t.FixedHost
		}
		if o.LoadMethod == nil {
			o.LoadMethod = t.LoadMethod
		}
		if o.ConnectTimeout == 0 && o.ReadTimeout == 0 && !o.Keepalive && len(o.SslProtocols) == 0 {
			o.ConnectTimeout, o.ReadTimeout, o.Keepalive = t.ConnectTimeout, t.ReadTimeout, t.Keepalive
			o.SslProtocols = append([]string(nil), t.SslProtocols...)
		}
		if o.HealthCheck == nil && t.HealthCheck != nil {
			o.HealthCheck = proto.Clone(t.HealthCheck).(*pb.SiteHealthCheck)
		}
	}
	if len(out.CacheRules) == 0 {
		out.CacheRules = cloneCacheRules(template.CacheRules)
	}
	if out.Https == nil && template.Https != nil {
		out.Https = &pb.SiteHTTPS{Hsts: template.Https.Hsts, Http2: template.Https.Http2}
	}
	if out.Advanced == nil && template.Advanced != nil {
		out.Advanced = proto.Clone(template.Advanced).(*pb.SiteAdvanced)
		if !websocketAllowed {
			out.Advanced.Websocket = false
		}
	}
	return out
}

func cloneCacheRules(in []*pb.SiteCacheRule) []*pb.SiteCacheRule {
	out := make([]*pb.SiteCacheRule, 0, len(in))
	for _, r := range in {
		out = append(out, proto.Clone(r).(*pb.SiteCacheRule))
	}
	return out
}
