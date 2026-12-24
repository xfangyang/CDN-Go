package configbundle

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"cdn-go/pkg/l2policy"
)

// L2NodePolicy is schema-2-only authoritative metadata. nil preserves the v1
// canonical bytes. TrustedL1 never contains sampled NIC or forwarding metadata.
type L2NodePolicy struct {
	Context      l2policy.Context `json:"context"`
	TrustedL1    []L1Peer         `json:"trusted_l1"`
	TrustedCAPEM string           `json:"trusted_ca_pem"`
}
type L1Peer struct {
	ID  string   `json:"id"`
	IPs []string `json:"ips"`
}
type L2Snapshot struct {
	Configs []L2Config `json:"configs"`
	Nodes   []L2Node   `json:"nodes"`
}
type L2Config struct {
	ID         string            `json:"id"`
	Mode       string            `json:"mode"`
	LoadMethod string            `json:"load_method"`
	Members    []l2policy.Member `json:"members"`
}
type L2Node struct {
	ID        string `json:"id"`
	MainIP    string `json:"main_ip"`
	ProbePort int    `json:"probe_port"`
	// Available is control-plane eligibility, not the local TCP probe result.
	// Unavailable members remain in the condition pool. / U-065.
	Available bool `json:"available"`
}

// HTTPSitePolicy is the M4 runtime minimum, not the full M6 site CRUD model.
// Every origin/cache value is explicit; there is no test TTL or cache default.
type HTTPSitePolicy struct {
	SitePolicy
	Origin                 OriginPolicy `json:"origin"`
	Cache                  CachePolicy  `json:"cache"`
	L2ConfigID             string       `json:"l2_config_id"`
	CertificateID          string       `json:"certificate_id"`
	PackageConnectionLimit uint32       `json:"package_connection_limit,omitempty"`
	// HTTPS options need SiteHTTPSCapability; nil keeps M4 bytes. / M6-slice S6, §9.9 HTTPS
	HTTPS *HTTPSOptions `json:"https,omitempty"`
	// Advanced needs SiteAdvancedCapability; nil keeps S6 bytes. / M6-03 R2, §9.9 高级设置
	Advanced *AdvancedOptions `json:"advanced,omitempty"`
	// ACL and CC need SiteAccessControlCapability; nil keeps older bytes. / M7-02, §9.12, §9.13
	ACL *ACLPolicy `json:"acl,omitempty"`
	CC  *CCPolicy  `json:"cc,omitempty"`
	// WAF needs WAFCapability (and WAFLibinjectionCapability when it runs SQL injection or XSS
	// detection); nil keeps older bytes. / M7-10, §9.14
	WAF *WAFPolicy `json:"waf,omitempty"`
}

// HTTPSOptions is the HTTPS tab subset rendered by Nginx.
type HTTPSOptions struct {
	ForceHTTPS bool `json:"force_https"`
	// RedirectPort is one of the site's HTTPS ports; 443 is omitted from the URL.
	RedirectPort int  `json:"redirect_port"`
	HSTS         bool `json:"hsts"`
	HTTP2        bool `json:"http2"`
	// HTTP3 adds QUIC listeners on the HTTPS ports; needs HTTP3Capability. / M6-03 A3
	HTTP3 bool `json:"http3,omitempty"`
	// TLS for visitors (M6-03 A3); empty keeps TLSv1.2/1.3 with OpenSSL's
	// default ciphers. Any of them needs SiteTLSCapability.
	SSLProtocols []string `json:"ssl_protocols,omitempty"`
	SSLCiphers   string   `json:"ssl_ciphers,omitempty"`
	OCSPStapling bool     `json:"ocsp_stapling,omitempty"`
}

var sslCiphers = regexp.MustCompile(`^[A-Za-z0-9:+!@=_.-]+$`)

// UsesTLS reports whether the options need SiteTLSCapability.
func (h HTTPSOptions) UsesTLS() bool {
	return len(h.SSLProtocols) > 0 || h.SSLCiphers != "" || h.OCSPStapling
}

// ValidateHTTPS checks the HTTPS tab against the site's ports.
func (v HTTPSitePolicy) ValidateHTTPS() error { return v.validateHTTPS() }

func (v HTTPSitePolicy) validateHTTPS() error {
	h := v.HTTPS
	if h == nil {
		return nil
	}
	if len(v.HTTPSPorts) == 0 {
		return ErrInvalid
	}
	if h.ForceHTTPS {
		if len(v.HTTPPorts) == 0 || !slices.Contains(v.HTTPSPorts, h.RedirectPort) {
			return ErrInvalid
		}
	} else if h.RedirectPort != 0 {
		return ErrInvalid
	}
	// QUIC only speaks TLS 1.3.
	if (h.SSLProtocols != nil && (!validProtocols(h.SSLProtocols) || (h.HTTP3 && !slices.Contains(h.SSLProtocols, "TLSv1.3")))) ||
		(h.SSLCiphers != "" && (len(h.SSLCiphers) > 1024 || !sslCiphers.MatchString(h.SSLCiphers))) {
		return ErrInvalid
	}
	return nil
}

type OriginPolicy struct {
	Address   string `json:"address"`
	Protocol  string `json:"protocol"`
	HTTPPort  int    `json:"http_port"`
	HTTPSPort int    `json:"https_port"`
	HostMode  string `json:"host_mode"`
	FixedHost string `json:"fixed_host"`
	// Servers and LoadMethod form the M6 origin pool. Empty keeps the M4
	// single-address bytes; non-empty requires OriginPoolCapability. / M6-slice S4
	Servers    []OriginServer `json:"servers,omitempty"`
	LoadMethod string         `json:"load_method,omitempty"`
	// HealthCheck probes every origin upstream; nil keeps earlier bytes and
	// needs no capability. / M6-03 A3, §9.9 健康检查
	HealthCheck *OriginHealthCheck `json:"health_check,omitempty"`
	// Origin tuning (M6-03 A3): seconds, 0 keeps the Nginx default of 60;
	// keepalive reuses origin connections; SSLProtocols limits HTTPS origins.
	// Any of them, or URL_HASH/LEAST_CONN/RANDOM, needs OriginTuningCapability.
	ConnectTimeout int      `json:"connect_timeout,omitempty"`
	ReadTimeout    int      `json:"read_timeout,omitempty"`
	Keepalive      bool     `json:"keepalive,omitempty"`
	SSLProtocols   []string `json:"ssl_protocols,omitempty"`
}

// TLSProtocols are the protocol names Nginx accepts, oldest first.
var TLSProtocols = []string{"TLSv1", "TLSv1.1", "TLSv1.2", "TLSv1.3"}

// validProtocols accepts a non-empty, duplicate-free subset of TLSProtocols.
func validProtocols(values []string) bool {
	if len(values) == 0 || len(values) > len(TLSProtocols) {
		return false
	}
	seen := map[string]bool{}
	for _, v := range values {
		if !slices.Contains(TLSProtocols, v) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

// UsesTuning reports whether the origin needs OriginTuningCapability.
func (v OriginPolicy) UsesTuning() bool {
	return v.ConnectTimeout != 0 || v.ReadTimeout != 0 || v.Keepalive || len(v.SSLProtocols) > 0 ||
		(v.LoadMethod != "" && v.LoadMethod != "ROUND_ROBIN" && v.LoadMethod != "IP_HASH")
}

// OriginHealthCheck sends "GET Path" with Host (empty: the site's first
// host) and marks a server down after repeated statuses outside Statuses.
type OriginHealthCheck struct {
	Host     string `json:"host"`
	Path     string `json:"path"`
	Statuses []int  `json:"statuses"`
}

// Validate checks the probe request is a plain path and the statuses are HTTP codes.
func (h OriginHealthCheck) Validate() error {
	if h.Host != "" {
		host, err := l2policy.CanonicalHost(h.Host)
		if err != nil || !validAddress(host) || strings.ToLower(h.Host) != h.Host {
			return ErrInvalid
		}
	}
	if len(h.Path) == 0 || len(h.Path) > 256 || h.Path[0] != '/' || !printable(h.Path, 256) || strings.ContainsAny(h.Path, " #") {
		return ErrInvalid
	}
	if len(h.Statuses) == 0 || len(h.Statuses) > 16 {
		return ErrInvalid
	}
	seen := map[int]bool{}
	for _, code := range h.Statuses {
		if code < 100 || code > 599 || seen[code] {
			return ErrInvalid
		}
		seen[code] = true
	}
	return nil
}

// OriginServer is one pool member. Backup members only receive traffic when
// every primary member is down, so IP_HASH (no backups in Nginx) rejects them.
type OriginServer struct {
	Address string `json:"address"`
	Weight  int    `json:"weight"`
	Backup  bool   `json:"backup"`
}
type CertificatePolicy struct {
	ID             string `json:"id"`
	CertificatePEM string `json:"certificate_pem"`
	PrivateKeyPEM  string `json:"private_key_pem"`
}

func validAddress(address string) bool {
	if ip, err := netip.ParseAddr(address); err == nil {
		return ip.Is4() && ip.IsGlobalUnicast() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && ip.String() == address
	}
	return validHost(address) && !strings.HasPrefix(address, "*.")
}

func (v OriginPolicy) Validate() error {
	if !validAddress(v.Address) || v.HTTPPort < 1 || v.HTTPPort > 65535 || v.HTTPSPort < 1 || v.HTTPSPort > 65535 {
		return ErrInvalid
	}
	switch v.Protocol {
	case "HTTP", "HTTPS", "FOLLOW_SCHEME", "FOLLOW_SCHEME_PORT":
	default:
		return ErrInvalid
	}
	if err := v.validatePool(); err != nil {
		return err
	}
	if v.HealthCheck != nil && v.HealthCheck.Validate() != nil {
		return ErrInvalid
	}
	if v.ConnectTimeout < 0 || v.ConnectTimeout > MaxOriginConnectTimeout || v.ReadTimeout < 0 ||
		v.ReadTimeout > MaxOriginReadTimeout || (v.SSLProtocols != nil && !validProtocols(v.SSLProtocols)) {
		return ErrInvalid
	}
	switch v.HostMode {
	case "REQUEST_HOST", "REQUEST_HOST_PORT":
		if v.FixedHost != "" {
			return ErrInvalid
		}
	case "FIXED":
		host, err := l2policy.CanonicalHost(v.FixedHost)
		if err != nil || !validAddress(host) || strings.ToLower(v.FixedHost) != v.FixedHost || strings.HasSuffix(v.FixedHost, ".") {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

func (v OriginPolicy) validatePool() error {
	if len(v.Servers) == 0 {
		if v.LoadMethod != "" {
			return ErrInvalid
		}
		return nil
	}
	if len(v.Servers) > 64 || !slices.Contains(OriginLoadMethods, v.LoadMethod) {
		return ErrInvalid
	}
	// Nginx hash, ip_hash and random have no backup servers.
	noBackup := v.LoadMethod == "IP_HASH" || v.LoadMethod == "URL_HASH" || v.LoadMethod == "RANDOM"
	seen, primary, domains := map[string]bool{}, "", 0
	for _, server := range v.Servers {
		if !validAddress(server.Address) || seen[server.Address] || server.Weight < 1 || server.Weight > 100 ||
			(server.Backup && noBackup) {
			return ErrInvalid
		}
		seen[server.Address] = true
		if _, err := netip.ParseAddr(server.Address); err != nil {
			domains++
		}
		if !server.Backup && primary == "" {
			primary = server.Address
		}
	}
	// One domain or only IPv4 addresses; Address names the first primary.
	if primary == "" || primary != v.Address || (domains > 0 && len(v.Servers) != 1) {
		return ErrInvalid
	}
	return nil
}

// UsesOriginPool reports whether a site needs OriginPoolCapability.
func (v HTTPSitePolicy) UsesOriginPool() bool { return len(v.Origin.Servers) > 0 }

func ParseV2Site(raw []byte) (HTTPSitePolicy, error) {
	var out HTTPSitePolicy
	if l2policy.StrictJSON(raw, &out) != nil || out.Origin.Validate() != nil || out.Cache.Validate() != nil || (out.L2ConfigID != "" && !validID(out.L2ConfigID)) || (out.CertificateID != "" && !validID(out.CertificateID)) {
		return HTTPSitePolicy{}, ErrInvalid
	}
	// Reuse all existing routing/log constraints without relaxing ParseSite.
	base, err := json.Marshal(out.SitePolicy)
	if err != nil {
		return HTTPSitePolicy{}, err
	}
	if _, err = ParseSite(base); err != nil {
		return HTTPSitePolicy{}, ErrInvalid
	}
	if (len(out.HTTPSPorts) > 0) != (out.CertificateID != "") || out.validateHTTPS() != nil ||
		(out.Advanced != nil && out.Advanced.Validate() != nil) ||
		(out.ACL != nil && out.ACL.Validate() != nil) || (out.CC != nil && out.CC.Validate() != nil) ||
		(out.WAF != nil && out.WAF.Validate() != nil) {
		return HTTPSitePolicy{}, ErrInvalid
	}
	return out, nil
}

func ParseCertificate(raw []byte) (CertificatePolicy, error) {
	var out CertificatePolicy
	if l2policy.StrictJSON(raw, &out) != nil || !validID(out.ID) || out.CertificatePEM == "" || out.PrivateKeyPEM == "" {
		return CertificatePolicy{}, ErrInvalid
	}
	if _, err := tls.X509KeyPair([]byte(out.CertificatePEM), []byte(out.PrivateKeyPEM)); err != nil {
		return CertificatePolicy{}, ErrInvalid
	}
	return out, nil
}

func (v L2Snapshot) Validate() error {
	if v.Configs == nil || v.Nodes == nil {
		return ErrInvalid
	}
	nodes, ips := map[string]bool{}, map[string]bool{}
	for _, node := range v.Nodes {
		ip, err := netip.ParseAddr(node.MainIP)
		if !validID(node.ID) || nodes[node.ID] || err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.String() != node.MainIP || ips[node.MainIP] || node.ProbePort < 1 || node.ProbePort > 65535 {
			return ErrInvalid
		}
		nodes[node.ID], ips[node.MainIP] = true, true
	}
	configs := map[string]bool{}
	for _, config := range v.Configs {
		if !validID(config.ID) || configs[config.ID] || config.Members == nil || l2policy.ValidateMembers(config.Members) != nil || (config.Mode != "CACHE_ONLY" && config.Mode != "GLOBAL") || (config.LoadMethod != "ROUND_ROBIN" && config.LoadMethod != "URL_HASH") {
			return ErrInvalid
		}
		configs[config.ID] = true
		for _, member := range config.Members {
			if !nodes[member.NodeID] {
				return ErrInvalid
			}
		}
	}
	return nil
}

func (b Bundle) validateL2() error {
	p := b.Node.L2Policy
	if p == nil || p.Context.Validate() != nil || p.Context.AreaID != b.Node.AreaID || p.TrustedL1 == nil || (b.Node.Type == "L1" && len(p.TrustedL1) > 0) || (b.Node.Type == "L2" && b.L2 != nil) {
		return ErrInvalid
	}
	if b.L2 != nil && b.L2.Validate() != nil {
		return ErrInvalid
	}
	if p.TrustedCAPEM != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(p.TrustedCAPEM)) {
			return ErrInvalid
		}
	}
	seenPeers, seenIPs := map[string]bool{}, map[string]bool{}
	for _, peer := range p.TrustedL1 {
		if !validID(peer.ID) || seenPeers[peer.ID] || len(peer.IPs) == 0 {
			return ErrInvalid
		}
		seenPeers[peer.ID] = true
		for _, address := range peer.IPs {
			ip, err := netip.ParseAddr(address)
			if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.String() != address || seenIPs[address] {
				return ErrInvalid
			}
			seenIPs[address] = true
		}
	}
	certificates := map[string]CertificatePolicy{}
	for _, raw := range b.Certificates {
		certificate, err := ParseCertificate(raw)
		if err != nil {
			return ErrInvalid
		}
		if _, ok := certificates[certificate.ID]; ok {
			return ErrInvalid
		}
		certificates[certificate.ID] = certificate
	}
	seenSites, listens := map[string]bool{}, map[string]bool{}
	packageLimits := make(map[string]uint32)
	parsed := make([]HTTPSitePolicy, 0, len(b.Sites))
	for _, raw := range b.Sites {
		site, err := ParseV2Site(raw)
		if err != nil || seenSites[site.ID] {
			return ErrInvalid
		}
		parsed = append(parsed, site)
		seenSites[site.ID] = true
		if limit, exists := packageLimits[site.UserPackageID]; exists && limit != site.PackageConnectionLimit {
			return ErrInvalid
		}
		packageLimits[site.UserPackageID] = site.PackageConnectionLimit
		if site.CertificateID != "" {
			if _, ok := certificates[site.CertificateID]; !ok {
				return ErrInvalid
			}
		}
		if site.L2ConfigID != "" {
			if b.Node.Type != "L1" || b.L2 == nil {
				return ErrInvalid
			}
			found := false
			for _, config := range b.L2.Configs {
				if config.ID == site.L2ConfigID {
					found = true
					break
				}
			}
			if !found {
				return ErrInvalid
			}
		}
		if p.TrustedCAPEM == "" && (site.Origin.Protocol == "HTTPS" || len(site.HTTPSPorts) > 0 && (site.L2ConfigID != "" || site.Origin.Protocol == "FOLLOW_SCHEME" || site.Origin.Protocol == "FOLLOW_SCHEME_PORT")) {
			return ErrInvalid
		}
		for _, ports := range [][]int{site.HTTPPorts, site.HTTPSPorts} {
			for _, port := range ports {
				for _, host := range site.Hosts {
					key := net.JoinHostPort(host, strconv.Itoa(port))
					if listens[key] {
						return ErrInvalid
					}
					listens[key] = true
				}
			}
		}
	}
	if validateWAFLibraries(b.WAFLibraries, parsed) != nil {
		return ErrInvalid
	}
	return b.validateStreams()
}

// validateStreams keeps (protocol, port) unique and TCP listeners off site
// ports; streams only reach entry (L1) nodes. / R-STREAM-01, U-083
func (b Bundle) validateStreams() error {
	if len(b.Streams) > 0 && b.Node.Type != "L1" {
		return ErrInvalid
	}
	sitePorts := map[int]bool{}
	for _, raw := range b.Sites {
		site, err := ParseV2Site(raw)
		if err != nil {
			return ErrInvalid
		}
		for _, p := range slices.Concat(site.HTTPPorts, site.HTTPSPorts) {
			sitePorts[p] = true
		}
	}
	ids, listens := map[string]bool{}, map[string]bool{}
	for _, raw := range b.Streams {
		stream, err := ParseV2Stream(raw)
		if err != nil || ids[stream.ID] {
			return ErrInvalid
		}
		ids[stream.ID] = true
		for _, l := range stream.Listens {
			key := l.Protocol + ":" + strconv.Itoa(l.Port)
			if listens[key] || (l.Protocol == "TCP" && sitePorts[l.Port]) {
				return ErrInvalid
			}
			listens[key] = true
		}
	}
	return nil
}

// RequiredCapabilities accompanies schema negotiation for L2 and package limits. / U-065, R-CC-07, R-PKG-11.
func RequiredCapabilities(b Bundle) []string {
	if b.SchemaVersion != L2SchemaVersion {
		return []string{}
	}
	out := []string{L2Capability}
	limit, pool, https, advanced, transfer, health, http3, tuning, tls := false, false, false, false, false, false, false, false, false
	slice := false
	access, waf, detector := false, false, false
	for _, raw := range b.Sites {
		var site struct {
			PackageConnectionLimit uint32 `json:"package_connection_limit"`
			Origin                 struct {
				Servers        []json.RawMessage `json:"servers"`
				HealthCheck    *json.RawMessage  `json:"health_check"`
				LoadMethod     string            `json:"load_method"`
				ConnectTimeout int               `json:"connect_timeout"`
				ReadTimeout    int               `json:"read_timeout"`
				Keepalive      bool              `json:"keepalive"`
				SSLProtocols   []string          `json:"ssl_protocols"`
			} `json:"origin"`
			HTTPS *struct {
				HTTP3        bool     `json:"http3"`
				SSLProtocols []string `json:"ssl_protocols"`
				SSLCiphers   string   `json:"ssl_ciphers"`
				OCSPStapling bool     `json:"ocsp_stapling"`
			} `json:"https"`
			Advanced *struct {
				Gzip          *json.RawMessage `json:"gzip"`
				UploadLimitMB int              `json:"upload_limit_mb"`
				CORS          *json.RawMessage `json:"cors"`
			} `json:"advanced"`
			ACL *json.RawMessage `json:"acl"`
			CC  *json.RawMessage `json:"cc"`
			WAF *WAFPolicy       `json:"waf"`
			Cache struct {
				Rules []struct {
					Slice bool `json:"slice"`
				} `json:"rules"`
			} `json:"cache"`
		}
		// Encode validates the complete site before publication. Here only the
		// feature fields are needed for the capability check.
		if json.Unmarshal(raw, &site) == nil {
			limit = limit || site.PackageConnectionLimit > 0
			pool = pool || len(site.Origin.Servers) > 0
			health = health || site.Origin.HealthCheck != nil
			https = https || site.HTTPS != nil
			http3 = http3 || (site.HTTPS != nil && site.HTTPS.HTTP3)
			o := OriginPolicy{LoadMethod: site.Origin.LoadMethod, ConnectTimeout: site.Origin.ConnectTimeout,
				ReadTimeout: site.Origin.ReadTimeout, Keepalive: site.Origin.Keepalive, SSLProtocols: site.Origin.SSLProtocols}
			tuning = tuning || o.UsesTuning()
			tls = tls || (site.HTTPS != nil && (HTTPSOptions{SSLProtocols: site.HTTPS.SSLProtocols,
				SSLCiphers: site.HTTPS.SSLCiphers, OCSPStapling: site.HTTPS.OCSPStapling}).UsesTLS())
			for _, rule := range site.Cache.Rules {
				slice = slice || rule.Slice
			}
			advanced = advanced || site.Advanced != nil
			access = access || site.ACL != nil || site.CC != nil
			if site.WAF != nil {
				waf = true
				detector = detector || site.WAF.NeedsLibinjection()
			}
			transfer = transfer || (site.Advanced != nil && (site.Advanced.Gzip != nil || site.Advanced.UploadLimitMB != 0 || site.Advanced.CORS != nil))
		}
	}
	if limit {
		out = append(out, PackageConnectionLimitCapability)
	}
	if pool {
		out = append(out, OriginPoolCapability)
	}
	if health {
		out = append(out, OriginHealthCapability)
	}
	if http3 {
		out = append(out, HTTP3Capability)
	}
	if tuning {
		out = append(out, OriginTuningCapability)
	}
	if slice {
		out = append(out, SliceCapability)
	}
	if tls {
		out = append(out, SiteTLSCapability)
	}
	if https {
		out = append(out, SiteHTTPSCapability)
	}
	if advanced {
		out = append(out, SiteAdvancedCapability)
	}
	if transfer {
		out = append(out, SiteTransferCapability)
	}
	if access {
		out = append(out, SiteAccessControlCapability)
	}
	if _, ok := b.Firewall["waf"]; ok || waf {
		out = append(out, WAFCapability)
	}
	if detector {
		out = append(out, WAFLibinjectionCapability)
	}
	if len(b.Streams) > 0 {
		out = append(out, StreamCapability)
	}
	return out
}
