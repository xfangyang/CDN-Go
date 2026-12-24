package configbundle

import (
	"cdn-go/pkg/nginxsetting"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"time"
)

const SchemaVersion uint32 = 1
const L2SchemaVersion uint32 = 2
const L2Capability = "l2-routing-v1"
const PackageConnectionLimitCapability = "package-connection-limit-v1"

// OriginPoolCapability marks agents that render weighted/backup origin pools. / M6-slice S4
const OriginPoolCapability = "origin-pool-v1"

// OriginHealthCapability marks agents that run active origin health checks. / M6-03 A3
const OriginHealthCapability = "origin-health-v1"

// HTTP3Capability marks agents whose OpenResty was built with QUIC. / M6-03 A3, §15.3
const HTTP3Capability = "http3"

// Facts a node can give the CC and WAF rules: the region database, and the TLS ClientHello
// fingerprint of the patched OpenResty. / M8, R-CC-06, R-CC-07
const (
	GeoRegionCapability      = "geo.region"
	TLSFingerprintCapability = "tls.fingerprint"
)

// OriginTuningCapability marks agents that render more load methods, origin
// timeouts, keepalive and origin TLS protocols. / M6-03 A3
const OriginTuningCapability = "origin-tuning-v1"

// SliceCapability marks agents that understand sliced cache rules. A node whose
// OpenResty lacks the slice module still applies them, fetching whole files. / R-SITE-06
const SliceCapability = "cache-slice-v1"

// SiteTLSCapability marks agents that render site TLS protocols, ciphers and
// OCSP stapling. / M6-03 A3
const SiteTLSCapability = "site-tls-v1"

// OriginLoadMethods are the pool balancing methods. / §9.9 负载方式
var OriginLoadMethods = []string{"ROUND_ROBIN", "IP_HASH", "URL_HASH", "LEAST_CONN", "RANDOM"}

// Limits of the origin timeouts in seconds; Nginx caps connect at 75.
const (
	MaxOriginConnectTimeout = 75
	MaxOriginReadTimeout    = 3600
)

// SiteHTTPSCapability marks agents that render force HTTPS, HSTS and HTTP/2. / M6-slice S6
const SiteHTTPSCapability = "site-https-v1"

var ErrInvalid = errors.New("invalid configuration bundle")
var ErrCapability = errors.New("configuration capability unsupported")

// Node contains only the authoritative service addresses, never sampled NIC metadata. / U-040。
type Node struct {
	ID       string        `json:"id"`
	Type     string        `json:"type"`
	AreaID   string        `json:"area_id"`
	Name     string        `json:"name"`
	IPs      []string      `json:"ips"`
	L2Policy *L2NodePolicy `json:"l2_policy,omitempty"`
}
type Keys struct {
	Day      string `json:"day"`
	Current  string `json:"current"`
	Previous string `json:"previous"`
}

// Bundle is the complete v1 envelope. Unavailable domains must be real empty collections.
// Q8: their typed policy contracts are introduced with their owning milestones, never accepted as arbitrary JSON.
type Bundle struct {
	SchemaVersion uint32                     `json:"schema_version"`
	Node          Node                       `json:"node"`
	Nginx         map[string]json.RawMessage `json:"nginx"`
	Firewall      map[string]json.RawMessage `json:"firewall"`
	ErrorPages    map[string]string          `json:"error_pages"`
	Sites         []json.RawMessage          `json:"sites"`
	Streams       []json.RawMessage          `json:"streams"`
	Certificates  []json.RawMessage          `json:"certificates"`
	CC            map[string]json.RawMessage `json:"cc"`
	ACL           []json.RawMessage          `json:"acl"`
	WAFLibraries  []json.RawMessage          `json:"waf_libraries"`
	L2            *L2Snapshot                `json:"l2"`
	Keys          Keys                       `json:"keys"`
	Digests       map[string]string          `json:"digests"`
}

func Empty(n Node, keys Keys) Bundle {
	return Bundle{
		SchemaVersion: SchemaVersion, Node: n, Keys: keys,
		Nginx: map[string]json.RawMessage{}, Firewall: map[string]json.RawMessage{}, ErrorPages: map[string]string{},
		Sites: []json.RawMessage{}, Streams: []json.RawMessage{}, Certificates: []json.RawMessage{}, CC: map[string]json.RawMessage{}, ACL: []json.RawMessage{}, WAFLibraries: []json.RawMessage{},
	}
}
func validID(s string) bool {
	n, e := strconv.ParseUint(s, 10, 63)
	return e == nil && n > 0 && strconv.FormatUint(n, 10) == s
}
func (b Bundle) Validate() error {
	if (b.SchemaVersion != SchemaVersion && b.SchemaVersion != L2SchemaVersion) || !validID(b.Node.ID) || !validID(b.Node.AreaID) || (b.Node.Type != "L1" && b.Node.Type != "L2") || len(b.Node.IPs) == 0 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, ip := range b.Node.IPs {
		a, e := netip.ParseAddr(ip)
		if e != nil || !a.Is4() || !a.IsGlobalUnicast() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.String() != ip || seen[ip] {
			return ErrInvalid
		}
		seen[ip] = true
	}
	if b.Keys.Current == "" {
		return ErrInvalid
	}
	if _, e := time.Parse("2006-01-02", b.Keys.Day); e != nil {
		return ErrInvalid
	}
	for _, k := range []string{b.Keys.Current, b.Keys.Previous} {
		if k == "" && k == b.Keys.Previous {
			continue
		}
		raw, e := base64.RawURLEncoding.DecodeString(k)
		if e != nil || len(raw) != 32 || base64.RawURLEncoding.EncodeToString(raw) != k {
			return ErrInvalid
		}
	}
	// U-042 confirms only the minimum Nginx table; future domains remain closed.
	if _, err := nginxsetting.Resolve(b.Nginx); err != nil {
		return ErrInvalid
	}
	if b.Nginx == nil || b.Firewall == nil || ValidateFirewall(b.Firewall) != nil || b.ErrorPages == nil || ValidateErrorPages(b.ErrorPages) != nil || b.Sites == nil || b.Streams == nil || b.Certificates == nil || b.CC == nil || len(b.CC) != 0 || b.ACL == nil || len(b.ACL) != 0 || b.WAFLibraries == nil {
		return ErrInvalid
	}
	if b.SchemaVersion == SchemaVersion {
		if len(b.Sites) != 0 || len(b.WAFLibraries) != 0 || len(b.Streams) != 0 || len(b.Certificates) != 0 || b.L2 != nil || b.Node.L2Policy != nil {
			return ErrInvalid
		}
		return nil
	}
	return b.validateL2()
}

// CheckCapabilities is shared with future real policy snapshot providers. / R-CC-07 拒绝而非静默忽略。
func CheckCapabilities(schema uint32, required, reported []string, schemas []uint32) error {
	if !slices.Contains(schemas, schema) {
		return ErrCapability
	}
	for _, capability := range required {
		if capability == "" || !slices.Contains(reported, capability) {
			return ErrCapability
		}
	}
	return nil
}
