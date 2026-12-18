package biz

import (
	"net/netip"
	"slices"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"
)

// SiteSettingsVersion is the schema version of cdn_site.settings. / §8.7
const SiteSettingsVersion = 1

// SiteOriginServer is one origin address in settings.origin. / §9.9 回源设置
type SiteOriginServer struct {
	Address string `json:"address"`
	Weight  uint32 `json:"weight"`
	Role    string `json:"role"`
}

// SiteOriginSettings is settings.origin. Values are always explicit after
// normalisation so node projection never guesses a default.
type SiteOriginSettings struct {
	Servers    []SiteOriginServer `json:"servers"`
	Protocol   string             `json:"protocol"`
	HTTPPort   int                `json:"http_port"`
	HTTPSPort  int                `json:"https_port"`
	HostMode   string             `json:"host_mode"`
	FixedHost  string             `json:"fixed_host"`
	LoadMethod string             `json:"load_method"`
	// HealthCheck is the §9.9 健康检查 probe; nil means none. / M6-03 A3
	HealthCheck *configbundle.OriginHealthCheck `json:"health_check,omitempty"`
	// Timeouts in seconds (0: Nginx default), keepalive and origin TLS. / M6-03 A3
	ConnectTimeout int      `json:"connect_timeout,omitempty"`
	ReadTimeout    int      `json:"read_timeout,omitempty"`
	Keepalive      bool     `json:"keepalive,omitempty"`
	SSLProtocols   []string `json:"ssl_protocols,omitempty"`
}

// SiteSettings is the stored settings document. Later tabs add sections.
type SiteSettings struct {
	Origin SiteOriginSettings       `json:"origin"`
	Cache  []configbundle.CacheRule `json:"cache,omitempty"`
	// nil in sites saved before S6 means DefaultSiteHTTPS.
	HTTPS *SiteHTTPSSettings `json:"https,omitempty"`
	// nil in sites saved before R2 means EmptySiteAdvanced. / M6-03
	Advanced *configbundle.AdvancedOptions `json:"advanced,omitempty"`
	// 访问日志 switches; nil logs no headers or body. / M6-03 A3
	Log *configbundle.LogOptions `json:"log,omitempty"`
	// CC 防护 tab, without the group references (columns of the site). / M7-05
	CC *SiteCCSettings `json:"cc,omitempty"`
	// WAF 防护 tab, without the selected libraries (rows of cdn_site_waf_library). / M7-10
	WAF *SiteWAFSettings `json:"waf,omitempty"`
}

func originAddressKind(address string) (ip bool, ok bool) {
	if a, err := netip.ParseAddr(address); err == nil {
		return true, a.Is4() && a.IsGlobalUnicast() && !a.IsLoopback() && !a.IsPrivate() && a.String() == address
	}
	d, err := NormalizeSiteDomain(address)
	return false, err == nil && !d.IsWildcard && d.Domain == address
}

// NormalizeSiteOrigin validates the origin tab. Addresses are several public
// IPv4 addresses or exactly one domain, never mixed. / §9.9, R-SITE-03.
// Default choices (spec does not fix them): protocol HTTP, ports 80/443,
// Host = request host, round robin, weight 1, role ONLINE.
func NormalizeSiteOrigin(in *pb.SiteOrigin, allowPrivate bool) (SiteOriginSettings, error) {
	if in == nil || len(in.Servers) == 0 || len(in.Servers) > 64 {
		return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
	}
	out := SiteOriginSettings{Protocol: "HTTP", HTTPPort: 80, HTTPSPort: 443, HostMode: "REQUEST_HOST", LoadMethod: "ROUND_ROBIN"}
	seen := map[string]bool{}
	ips, domains, online := 0, 0, 0
	for _, s := range in.Servers {
		if s == nil {
			return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
		}
		address := strings.ToLower(strings.TrimSpace(s.Address))
		isIP, ok := originAddressKind(address)
		if isIP && !ok && allowPrivate {
			if a, err := netip.ParseAddr(address); err == nil && a.Is4() && a.IsPrivate() && a.String() == address {
				ok = true
			}
		}
		if !ok || seen[address] {
			return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
		}
		seen[address] = true
		if isIP {
			ips++
		} else {
			domains++
		}
		weight := s.GetWeight()
		if s.Weight == nil {
			weight = 1
		}
		if weight < 1 || weight > 100 {
			return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
		}
		role := "ONLINE"
		switch s.GetRole() {
		case pb.SiteOriginRole_SITE_ORIGIN_ROLE_UNSPECIFIED, pb.SiteOriginRole_SITE_ORIGIN_ROLE_ONLINE:
			online++
		case pb.SiteOriginRole_SITE_ORIGIN_ROLE_OFFLINE:
			role = "OFFLINE"
		case pb.SiteOriginRole_SITE_ORIGIN_ROLE_BACKUP:
			role = "BACKUP"
		default:
			return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
		}
		out.Servers = append(out.Servers, SiteOriginServer{Address: address, Weight: weight, Role: role})
	}
	if online == 0 || (domains > 0 && (domains != 1 || ips != 0)) {
		return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
	}
	switch in.GetProtocol() {
	case pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_UNSPECIFIED, pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_HTTP:
	case pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_HTTPS:
		out.Protocol = "HTTPS"
	case pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_FOLLOW_SCHEME:
		out.Protocol = "FOLLOW_SCHEME"
	case pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_FOLLOW_SCHEME_PORT:
		out.Protocol = "FOLLOW_SCHEME_PORT"
	default:
		return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
	}
	for _, p := range []struct {
		value *uint32
		dst   *int
	}{{in.HttpPort, &out.HTTPPort}, {in.HttpsPort, &out.HTTPSPort}} {
		if p.value != nil {
			if *p.value < 1 || *p.value > 65535 {
				return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
			}
			*p.dst = int(*p.value)
		}
	}
	switch in.GetHostMode() {
	case pb.SiteOriginHostMode_SITE_ORIGIN_HOST_MODE_UNSPECIFIED, pb.SiteOriginHostMode_SITE_ORIGIN_HOST_MODE_REQUEST_HOST:
	case pb.SiteOriginHostMode_SITE_ORIGIN_HOST_MODE_REQUEST_HOST_PORT:
		out.HostMode = "REQUEST_HOST_PORT"
	case pb.SiteOriginHostMode_SITE_ORIGIN_HOST_MODE_FIXED:
		out.HostMode = "FIXED"
		d, err := NormalizeSiteDomain(in.GetFixedHost())
		if err != nil || d.IsWildcard {
			return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
		}
		out.FixedHost = d.Domain
	default:
		return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
	}
	if out.HostMode != "FIXED" && in.GetFixedHost() != "" {
		return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
	}
	switch in.GetLoadMethod() {
	case pb.SiteLoadMethod_SITE_LOAD_METHOD_UNSPECIFIED, pb.SiteLoadMethod_SITE_LOAD_METHOD_ROUND_ROBIN:
	case pb.SiteLoadMethod_SITE_LOAD_METHOD_IP_HASH, pb.SiteLoadMethod_SITE_LOAD_METHOD_URL_HASH,
		pb.SiteLoadMethod_SITE_LOAD_METHOD_LEAST_CONN, pb.SiteLoadMethod_SITE_LOAD_METHOD_RANDOM:
		out.LoadMethod = strings.TrimPrefix(in.GetLoadMethod().String(), "SITE_LOAD_METHOD_")
	default:
		return SiteOriginSettings{}, SiteError("INVALID_ORIGIN")
	}
	// Nginx ip_hash, hash and random have no backup servers; say so instead
	// of dropping them. / M6-slice S4, M6-03 A3
	noBackup := out.LoadMethod == "IP_HASH" || out.LoadMethod == "URL_HASH" || out.LoadMethod == "RANDOM"
	if noBackup && slices.ContainsFunc(out.Servers, func(s SiteOriginServer) bool { return s.Role == "BACKUP" }) {
		return SiteOriginSettings{}, SiteError("ORIGIN_BACKUP_WITH_IP_HASH")
	}
	out.ConnectTimeout, out.ReadTimeout, out.Keepalive = int(in.GetConnectTimeout()), int(in.GetReadTimeout()), in.GetKeepalive()
	if out.ConnectTimeout > configbundle.MaxOriginConnectTimeout || out.ReadTimeout > configbundle.MaxOriginReadTimeout {
		return SiteOriginSettings{}, SiteError("INVALID_ORIGIN_TUNING")
	}
	if len(in.GetSslProtocols()) > 0 {
		protocols, err := normalizeTLSProtocols(in.GetSslProtocols())
		if err != nil {
			return SiteOriginSettings{}, SiteError("INVALID_ORIGIN_TUNING")
		}
		out.SSLProtocols = protocols
	}
	if h := in.GetHealthCheck(); h != nil {
		check, err := normalizeSiteHealthCheck(h)
		if err != nil {
			return SiteOriginSettings{}, err
		}
		out.HealthCheck = check
	}
	return out, nil
}

// normalizeSiteHealthCheck fills the path "/" and status 200 defaults. / §9.9 健康检查
func normalizeSiteHealthCheck(h *pb.SiteHealthCheck) (*configbundle.OriginHealthCheck, error) {
	out := &configbundle.OriginHealthCheck{Path: strings.TrimSpace(h.GetPath()), Statuses: []int{}}
	if out.Path == "" {
		out.Path = "/"
	}
	if host := strings.TrimSpace(h.GetHost()); host != "" {
		name, port, hasPort := strings.Cut(host, ":")
		d, err := NormalizeSiteDomain(name)
		if err != nil || d.IsWildcard {
			return nil, SiteError("INVALID_HEALTH_CHECK")
		}
		out.Host = d.Domain
		if hasPort {
			out.Host += ":" + port
		}
	}
	for _, code := range h.GetStatuses() {
		if !slices.Contains(out.Statuses, int(code)) {
			out.Statuses = append(out.Statuses, int(code))
		}
	}
	if len(out.Statuses) == 0 {
		out.Statuses = []int{200}
	}
	if out.Validate() != nil {
		return nil, SiteError("INVALID_HEALTH_CHECK")
	}
	return out, nil
}

// SiteOriginDTO converts stored settings back to the API shape.
func SiteOriginDTO(s SiteOriginSettings) *pb.SiteOrigin {
	out := &pb.SiteOrigin{}
	for _, server := range s.Servers {
		w, role := server.Weight, pb.SiteOriginRole(pb.SiteOriginRole_value["SITE_ORIGIN_ROLE_"+server.Role])
		out.Servers = append(out.Servers, &pb.SiteOriginServer{Address: server.Address, Weight: &w, Role: &role})
	}
	protocol := pb.SiteOriginProtocol(pb.SiteOriginProtocol_value["SITE_ORIGIN_PROTOCOL_"+s.Protocol])
	hostMode := pb.SiteOriginHostMode(pb.SiteOriginHostMode_value["SITE_ORIGIN_HOST_MODE_"+s.HostMode])
	load := pb.SiteLoadMethod(pb.SiteLoadMethod_value["SITE_LOAD_METHOD_"+s.LoadMethod])
	httpPort, httpsPort, fixed := uint32(s.HTTPPort), uint32(s.HTTPSPort), s.FixedHost
	out.Protocol, out.HostMode, out.LoadMethod = &protocol, &hostMode, &load
	out.HttpPort, out.HttpsPort, out.FixedHost = &httpPort, &httpsPort, &fixed
	out.ConnectTimeout, out.ReadTimeout, out.Keepalive = uint32(s.ConnectTimeout), uint32(s.ReadTimeout), s.Keepalive
	out.SslProtocols = slices.Clone(s.SSLProtocols)
	if h := s.HealthCheck; h != nil {
		out.HealthCheck = &pb.SiteHealthCheck{Host: h.Host, Path: h.Path}
		for _, code := range h.Statuses {
			out.HealthCheck.Statuses = append(out.HealthCheck.Statuses, uint32(code))
		}
	}
	return out
}

// SiteHTTPSSettings is settings.https. / §9.9 HTTPS 设置, M6-slice S6
type SiteHTTPSSettings struct {
	ForceHTTPS   bool `json:"force_https"`
	RedirectPort int  `json:"redirect_port"`
	HSTS         bool `json:"hsts"`
	HTTP2        bool `json:"http2"`
	HTTP3        bool `json:"http3,omitempty"`
	// SSL 配置 (M6-03 A3): "" or RECOMMENDED, COMPATIBLE, CUSTOM; custom
	// keeps its own protocols and ciphers.
	SSLMode      string   `json:"ssl_mode,omitempty"`
	SSLProtocols []string `json:"ssl_protocols,omitempty"`
	SSLCiphers   string   `json:"ssl_ciphers,omitempty"`
	OCSPStapling bool     `json:"ocsp_stapling,omitempty"`
}

// CompatibleSSLCiphers re-enables the legacy suites TLS 1.0 and 1.1 need.
const CompatibleSSLCiphers = "DEFAULT:@SECLEVEL=0"

// normalizeTLSProtocols orders and validates protocol names.
func normalizeTLSProtocols(in []string) ([]string, error) {
	seen := map[string]bool{}
	for _, raw := range in {
		i := slices.IndexFunc(configbundle.TLSProtocols, func(p string) bool { return strings.EqualFold(strings.TrimSpace(raw), p) })
		if i < 0 || seen[configbundle.TLSProtocols[i]] {
			return nil, SiteError("INVALID_HTTPS")
		}
		seen[configbundle.TLSProtocols[i]] = true
	}
	out := []string{}
	for _, p := range configbundle.TLSProtocols {
		if seen[p] {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, SiteError("INVALID_HTTPS")
	}
	return out, nil
}

// SiteTLSOptions returns the protocols and ciphers sent to the node; empty
// keeps the node default (TLS 1.2 and 1.3). / M6-03 A3
func (s SiteHTTPSSettings) SiteTLSOptions() ([]string, string) {
	switch s.SSLMode {
	case "COMPATIBLE":
		return slices.Clone(configbundle.TLSProtocols), CompatibleSSLCiphers
	case "CUSTOM":
		return slices.Clone(s.SSLProtocols), s.SSLCiphers
	}
	return nil, ""
}

// DefaultSiteHTTPS matches R-CERT-04: HTTP/2 on, no force HTTPS, no HSTS.
func DefaultSiteHTTPS() SiteHTTPSSettings { return SiteHTTPSSettings{HTTP2: true} }

// NormalizeSiteHTTPS validates the HTTPS tab against the site's ports. Force
// HTTPS needs both listeners; the redirect port defaults to the first HTTPS port.
func NormalizeSiteHTTPS(in *pb.SiteHTTPS, ports SitePorts) (SiteHTTPSSettings, error) {
	out := DefaultSiteHTTPS()
	if in == nil {
		return out, nil
	}
	out.HSTS, out.HTTP3, out.OCSPStapling = in.GetHsts(), in.GetHttp3(), in.GetOcspStapling()
	switch in.GetSslMode() {
	case pb.SiteSslMode_SITE_SSL_MODE_UNSPECIFIED, pb.SiteSslMode_SITE_SSL_MODE_RECOMMENDED:
	case pb.SiteSslMode_SITE_SSL_MODE_COMPATIBLE:
		out.SSLMode = "COMPATIBLE"
	case pb.SiteSslMode_SITE_SSL_MODE_CUSTOM:
		protocols, err := normalizeTLSProtocols(in.GetSslProtocols())
		if err != nil {
			return SiteHTTPSSettings{}, err
		}
		out.SSLMode, out.SSLProtocols, out.SSLCiphers = "CUSTOM", protocols, strings.TrimSpace(in.GetSslCiphers())
		probe := configbundle.HTTPSitePolicy{SitePolicy: configbundle.SitePolicy{HTTPSPorts: []int{443}},
			HTTPS: &configbundle.HTTPSOptions{SSLProtocols: protocols, SSLCiphers: out.SSLCiphers}}
		if probe.ValidateHTTPS() != nil {
			return SiteHTTPSSettings{}, SiteError("INVALID_HTTPS")
		}
	default:
		return SiteHTTPSSettings{}, SiteError("INVALID_HTTPS")
	}
	if protocols, _ := out.SiteTLSOptions(); out.HTTP3 && protocols != nil && !slices.Contains(protocols, "TLSv1.3") {
		return SiteHTTPSSettings{}, SiteError("INVALID_HTTPS")
	}
	if out.HTTP3 && (!ports.HTTPSEnabled || len(ports.HTTPSPorts) == 0) {
		return SiteHTTPSSettings{}, SiteError("INVALID_HTTPS")
	}
	if in.Http2 != nil {
		out.HTTP2 = in.GetHttp2()
	}
	if !in.GetForceHttps() {
		if in.RedirectPort != nil && in.GetRedirectPort() != 0 {
			return SiteHTTPSSettings{}, SiteError("INVALID_HTTPS")
		}
		return out, nil
	}
	if !ports.HTTPEnabled || !ports.HTTPSEnabled || len(ports.HTTPSPorts) == 0 {
		return SiteHTTPSSettings{}, SiteError("INVALID_HTTPS")
	}
	out.ForceHTTPS, out.RedirectPort = true, ports.HTTPSPorts[0]
	if in.RedirectPort != nil {
		out.RedirectPort = int(in.GetRedirectPort())
		if !slices.Contains(ports.HTTPSPorts, out.RedirectPort) {
			return SiteHTTPSSettings{}, SiteError("INVALID_HTTPS")
		}
	}
	return out, nil
}

// SiteHTTPSDTO converts stored settings back to the API shape.
func SiteHTTPSDTO(s SiteHTTPSSettings) *pb.SiteHTTPS {
	out := &pb.SiteHTTPS{ForceHttps: s.ForceHTTPS, Hsts: s.HSTS, Http2: &s.HTTP2, Http3: s.HTTP3,
		SslMode: pb.SiteSslMode_SITE_SSL_MODE_RECOMMENDED, OcspStapling: s.OCSPStapling}
	if s.SSLMode != "" {
		out.SslMode = pb.SiteSslMode(pb.SiteSslMode_value["SITE_SSL_MODE_"+s.SSLMode])
	}
	if s.SSLMode == "CUSTOM" {
		out.SslProtocols, out.SslCiphers = slices.Clone(s.SSLProtocols), s.SSLCiphers
	}
	if s.ForceHTTPS {
		port := uint32(s.RedirectPort)
		out.RedirectPort = &port
	}
	return out
}
