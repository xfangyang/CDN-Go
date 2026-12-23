package biz

import (
	"encoding/json"
	"io"
	"math"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"cdn-go/pkg/dnsprovider"
	kerrors "github.com/go-kratos/kratos/v2/errors"
)

const DNSRecordTaskType = "DNS_RECORD"

func DNSError(reason string) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("DNS_"+reason, "DNS 资源不存在")
	case "NO_DNS_API":
		return kerrors.BadRequest("DNS_"+reason, "还没有添加 DNS API，请先在“DNS API”页面添加解析商账号")
	case "NO_CNAME":
		return kerrors.BadRequest("DNS_"+reason, "套餐的 CNAME 地址还没有生成，请稍后再试")
	case "IN_USE", "CONFLICT_REVISION", "TARGET_CHANGED", "FOREIGN_RECORD", "UNCERTAIN_EFFECT":
		return kerrors.Conflict("DNS_"+reason, "DNS 资源仍被引用、已变更或外部效果待核实")
	// 服务商侧问题用 4xx：5xx 会被传输层统一改写成“服务内部错误”，操作者无从下手。
	case "PROVIDER_UNAVAILABLE":
		return kerrors.New(424, "DNS_"+reason, "无法连接或无法理解 DNS 服务商的响应：请稍后重试；持续失败请检查服务器出网和服务商状态")
	case "PROVIDER_REJECTED":
		return kerrors.New(422, "DNS_"+reason, "DNS 服务商拒绝了请求：请检查 DNS 账号的密钥是否有效、是否有该域名的解析管理权限，以及域名是否托管在该账号下")
	case "PROVIDER_RATE_LIMITED":
		return kerrors.New(429, "DNS_"+reason, "DNS 服务商限流：请稍后再试")
	case "PROVIDER_LINES_EMPTY":
		return kerrors.New(422, "DNS_"+reason, "DNS 服务商没有返回可用线路：请确认域名已在该服务商处托管且套餐支持分线路解析，必要时到“DNS 账号”重新校验")
	default:
		return kerrors.BadRequest("DNS_"+reason, "DNS 参数无效")
	}
}

// DNSCredentials is sealed as a whole; neither task payloads nor query DTOs contain it.
type DNSCredentials struct {
	Credentials  map[string]string `json:"credentials"`
	ContactEmail string            `json:"contact_email,omitempty"`
}

func (DNSCredentials) String() string     { return "DNSCredentials{redacted}" }
func (d DNSCredentials) GoString() string { return d.String() }

func ParseDNSCredentials(provider, raw string) (DNSCredentials, error) {
	var d DNSCredentials
	if len(raw) == 0 || len(raw) > 16384 {
		return d, DNSError("INVALID_CREDENTIALS")
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return DNSCredentials{}, DNSError("INVALID_CREDENTIALS")
	}
	var tail any
	if dec.Decode(&tail) != io.EOF {
		return DNSCredentials{}, DNSError("INVALID_CREDENTIALS")
	}
	keys := map[string][]string{
		"aliyun":      {"access_key_id", "access_key_secret", "security_token"},
		"dnspod":      {"secret_id", "secret_key", "session_token", "login_token"},
		"dnspod_intl": {"login_token"},
		"huaweicloud": {"access_key", "secret_key", "security_token"},
		"cloudflare":  {"api_token"},
		"dnsla":       {"api_id", "api_secret"},
		"dns51":       {"api_key", "api_secret"},
		"dnscom":      {"api_key", "api_secret"},
		"jdcloud":     {"access_key_id", "access_key_secret"},
	}
	allowed, ok := keys[provider]
	if !ok {
		return DNSCredentials{}, DNSError("INVALID_PROVIDER")
	}
	for k, value := range d.Credentials {
		if !slices.Contains(allowed, k) || len(value) > 8192 || strings.ContainsAny(value, "\r\n") {
			return DNSCredentials{}, DNSError("INVALID_CREDENTIALS")
		}
	}
	if _, err := dnsprovider.New(d.Config(provider)); err != nil {
		return DNSCredentials{}, DNSError("INVALID_CREDENTIALS")
	}
	return d, nil
}

func (d DNSCredentials) Config(provider string) dnsprovider.Config {
	return dnsprovider.Config{Provider: provider, Credentials: d.Credentials, ContactEmail: d.ContactEmail}
}

var dnsLabelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func DNSName(raw string) (string, error) {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if len(name) > 253 || !strings.Contains(name, ".") {
		return "", DNSError("INVALID_DOMAIN")
	}
	for _, label := range strings.Split(name, ".") {
		if !dnsLabelPattern.MatchString(label) {
			return "", DNSError("INVALID_DOMAIN")
		}
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return "", DNSError("INVALID_DOMAIN")
	}
	return name, nil
}

// DNSTarget is immutable within a task. U-056: credentials are resolved at execution.
type DNSTarget struct {
	AccountID    uint64           `json:"account_id"`
	RootDomainID uint64           `json:"root_domain_id"`
	Zone         dnsprovider.Zone `json:"zone"`
}

// DNSDesired is internal domain input, not a portal endpoint for arbitrary DNS writes.
// Key identifies exactly one native object; future line/package producers join the inventory transaction.
type DNSDesired struct {
	Key, Kind, Operation string
	Force                bool
	RootDomainID         uint64
	Record               dnsprovider.Record
	NodeIDs, NodeIPIDs   []uint64
	DependsOn            []uint64
}

func ValidateDNSDesired(d *DNSDesired) error {
	if d == nil || d.Key == "" || len(d.Key) > 512 || !ValidNodeID(d.RootDomainID) || !slices.Contains([]string{"UPSERT", "DELETE"}, d.Operation) {
		return DNSError("INVALID_RECORD")
	}
	name, err := DNSName(d.Record.Name)
	if err != nil {
		return err
	}
	d.Record.Name = name
	if (d.Kind != "LINE_A" || d.Record.Type != "A") && (d.Kind != "PACKAGE_CNAME" || d.Record.Type != "CNAME") {
		return DNSError("INVALID_RECORD")
	}
	if d.Record.TTL < 1 || d.Record.TTL > math.MaxUint32 || len(d.Record.Values) == 0 {
		return DNSError("INVALID_RECORD")
	}
	for i, value := range d.Record.Values {
		if d.Record.Type == "A" {
			ip, e := netip.ParseAddr(value)
			if e != nil || !ip.Is4() {
				return DNSError("INVALID_RECORD")
			}
			d.Record.Values[i] = ip.String()
		} else {
			if len(d.Record.Values) != 1 {
				return DNSError("INVALID_RECORD")
			}
			v, e := DNSName(value)
			if e != nil {
				return e
			}
			d.Record.Values[i] = v
		}
	}
	if d.Record.Line == "" {
		d.Record.Line = "DEFAULT"
	}
	for _, ids := range [][]uint64{d.NodeIDs, d.NodeIPIDs, d.DependsOn} {
		for _, id := range ids {
			if !ValidNodeID(id) {
				return DNSError("INVALID_RECORD")
			}
		}
	}
	return nil
}

func DNSRecordEqual(a, b dnsprovider.Record) bool {
	av, bv := slices.Clone(a.Values), slices.Clone(b.Values)
	slices.Sort(av)
	slices.Sort(bv)
	weightEqual := a.Weight == nil && b.Weight == nil || a.Weight != nil && b.Weight != nil && *a.Weight == *b.Weight
	return strings.EqualFold(strings.TrimSuffix(a.Name, "."), strings.TrimSuffix(b.Name, ".")) && a.Type == b.Type &&
		a.Line == b.Line && slices.Equal(av, bv) && a.TTL == b.TTL && weightEqual && a.Enabled == b.Enabled && a.Proxied == b.Proxied
}

func DNSRecordReady(r dnsprovider.Record) bool {
	switch strings.ToUpper(r.State) {
	case "", "ACTIVE", "ENABLE", "ENABLED", "DISABLE", "DISABLED", "PAUSE", "PAUSED", "FREEZE":
		return true
	default:
		return false
	}
}

// An omitted weight means the caller left the provider default unchanged.
func DNSIntentMatches(actual, expected dnsprovider.Record) bool {
	if expected.Weight == nil {
		expected.Weight = actual.Weight
	}
	return DNSRecordEqual(actual, expected)
}
