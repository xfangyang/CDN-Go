package biz

import (
	"net"
	"slices"
	"strings"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// DefaultSiteDomainLimit is R-SITE-09's default; the resource configuration may lower or raise it.
const DefaultSiteDomainLimit = 100

// SiteError maps website failures to stable reasons. / 网站错误码。
func SiteError(reason string) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("SITE_"+reason, "网站不存在")
	case "DOMAIN_TAKEN", "CONFLICT_REVISION":
		return kerrors.Conflict("SITE_"+reason, "域名已被其他网站使用，或网站已被修改，请刷新后重试")
	case "QUOTA_EXCEEDED":
		return kerrors.Forbidden("SITE_"+reason, "套餐的网站数量已达上限")
	case "DOMAIN_QUOTA_EXCEEDED":
		return kerrors.Forbidden("SITE_"+reason, "套餐的域名数量已达上限")
	case "ROOT_DOMAIN_QUOTA_EXCEEDED":
		return kerrors.Forbidden("SITE_"+reason, "套餐的主域名数量已达上限")
	case "NONSTD_PORT_QUOTA_EXCEEDED":
		return kerrors.Forbidden("SITE_"+reason, "套餐的非标端口数量已达上限")
	case "PORT_NOT_ALLOWED":
		return kerrors.BadRequest("SITE_"+reason, "端口不在允许范围内，或已被禁用")
	case "PORT_USED_BY_STREAM":
		return kerrors.Conflict("SITE_"+reason, "端口已被四层转发的 TCP 监听使用")
	case "GROUP_NOT_FOUND":
		return kerrors.NotFound("SITE_"+reason, "分组不存在")
	case "GROUP_TAKEN":
		return kerrors.Conflict("SITE_"+reason, "已有同名分组")
	case "INVALID_GROUP":
		return kerrors.BadRequest("SITE_"+reason, "分组名称不能为空，且不超过 64 个字符")
	case "INVALID_BATCH":
		return kerrors.BadRequest("SITE_"+reason, "批量添加格式应为 domain=a.com,b.com|ip=192.0.2.1，每行一个网站，最多 100 行")
	case "BATCH_SKIPPED":
		return kerrors.BadRequest("SITE_"+reason, "前面的行失败，此行未处理")
	case "CERTIFICATE_NOT_READY":
		return kerrors.BadRequest("SITE_"+reason, "证书尚未签发成功，暂不能用于网站")
	case "WEBSOCKET_NOT_ALLOWED":
		return kerrors.Forbidden("SITE_"+reason, "当前套餐不支持 WebSocket")
	case "HTTP3_NOT_ALLOWED":
		return kerrors.Forbidden("SITE_"+reason, "当前套餐不支持 HTTP/3")
	case "INVALID_REDIRECT":
		return kerrors.BadRequest("SITE_"+reason, "URL 转向规则无效：目标须为完整的 http(s) 地址，状态码为 301 或 302，匹配规则须为有效的正则表达式")
	case "INVALID_HOTLINK":
		return kerrors.BadRequest("SITE_"+reason, "防盗链设置无效：请填写有效域名，通配符只能用于最左一级")
	case "INVALID_HEADER":
		return kerrors.BadRequest("SITE_"+reason, "请求头或响应头无效：名称只能含字母、数字和连字符，且不能改写 Host、Connection 等保留头")
	case "INVALID_ERROR_PAGE":
		return kerrors.BadRequest("SITE_"+reason, "自定义错误页无效：只支持 404 和 50x，每页不超过 64 KB")
	case "INVALID_TRANSFER":
		return kerrors.BadRequest("SITE_"+reason, "Gzip、上传限制或跨域设置无效：MIME 类型如 text/css，上传限制不超过 10240 MB，跨域来源须为 * 或完整的 http(s) 来源，* 不能与携带凭据同时使用")
	case "INVALID_HTTPS":
		return kerrors.BadRequest("SITE_"+reason, "HTTPS 设置无效：强制 HTTPS 需同时开启 HTTP 和 HTTPS，跳转端口须是网站的 HTTPS 端口；HTTP/3 需要开启 HTTPS 且协议包含 TLSv1.3；自定义 SSL 配置须选择协议，加密套件只能含字母、数字和 :+!@=_.-")
	case "INVALID_ORIGIN_TUNING":
		return kerrors.BadRequest("SITE_"+reason, "回源超时或回源 SSL 协议无效：连接超时不超过 75 秒，回源超时不超过 3600 秒，协议只能是 TLSv1、TLSv1.1、TLSv1.2、TLSv1.3")
	case "INVALID_HEALTH_CHECK":
		return kerrors.BadRequest("SITE_"+reason, "健康检查设置无效：路径须以 / 开头且不含空格，检查域名须为有效域名，有效状态码为 100 到 599，最多 16 个")
	case SiteWAFNotAllowed:
		return kerrors.Forbidden("SITE_"+reason, "当前网站使用的套餐没有 WAF 防护权限")
	case "INVALID_WAF":
		return kerrors.BadRequest("SITE_"+reason, "WAF 防护设置无效：内置模块只能是关闭、观察或防护，规则库不能重复且最多 20 个")
	case "WAF_LIBRARY_UNAVAILABLE":
		return kerrors.BadRequest("SITE_"+reason, "所选 WAF 规则库不存在或不能使用")
	case "INVALID_ACCESS_LOG":
		return kerrors.BadRequest("SITE_"+reason, "访问日志设置无效：请求体记录上限为 1 到 64 KB")
	default:
		return kerrors.BadRequest("SITE_"+reason, "网站参数无效")
	}
}

var siteDomainProfile = idna.New(idna.MapForLookup(), idna.ValidateLabels(true), idna.StrictDomainName(true), idna.VerifyDNSLength(true), idna.BidiRule())

// SiteDomain is one normalised website domain. / 规范化后的网站域名。
type SiteDomain struct {
	Domain     string
	IsWildcard bool
}

// NormalizeSiteDomain lowercases, converts IDN to Punycode and accepts only a
// leftmost single-label wildcard. / R-SITE-11.
func NormalizeSiteDomain(raw string) (SiteDomain, error) {
	s := strings.TrimSuffix(strings.TrimSpace(raw), ".")
	if s == "" || strings.ContainsAny(s, " \t/:@") {
		return SiteDomain{}, SiteError("INVALID_DOMAIN")
	}
	wildcard := strings.HasPrefix(s, "*.")
	if wildcard {
		s = s[2:]
	}
	if strings.Contains(s, "*") || net.ParseIP(s) != nil {
		return SiteDomain{}, SiteError("INVALID_DOMAIN")
	}
	ascii, err := siteDomainProfile.ToASCII(s)
	if err != nil || !strings.Contains(ascii, ".") || len(ascii) > 253 {
		return SiteDomain{}, SiteError("INVALID_DOMAIN")
	}
	ascii = strings.ToLower(ascii)
	if wildcard {
		if len(ascii)+2 > 253 {
			return SiteDomain{}, SiteError("INVALID_DOMAIN")
		}
		return SiteDomain{Domain: "*." + ascii, IsWildcard: true}, nil
	}
	return SiteDomain{Domain: ascii}, nil
}

// ParseSiteDomains splits on whitespace (spaces or newlines), normalises each
// domain and rejects duplicates and lists above limit. / R-SITE-09, R-SITE-11.
func ParseSiteDomains(input []string, limit int) ([]SiteDomain, error) {
	if limit <= 0 {
		limit = DefaultSiteDomainLimit
	}
	var out []SiteDomain
	seen := map[string]bool{}
	for _, chunk := range input {
		for _, raw := range strings.Fields(chunk) {
			d, err := NormalizeSiteDomain(raw)
			if err != nil {
				return nil, err
			}
			if seen[d.Domain] {
				return nil, SiteError("DUPLICATE_DOMAIN")
			}
			seen[d.Domain] = true
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return nil, SiteError("INVALID_DOMAIN")
	}
	if len(out) > limit {
		return nil, SiteError("TOO_MANY_DOMAINS")
	}
	return out, nil
}

// SitePorts carries the two listener groups after validation.
type SitePorts struct {
	HTTPEnabled  bool
	HTTPPorts    []int
	HTTPSEnabled bool
	HTTPSPorts   []int
	ForceHTTPS   bool
}

// ValidateSitePorts enforces R-SITE-07's range, uniqueness and cross-group rules.
// allowed reports whether a non-standard port is permitted by the resource
// configuration; nil allows only 80 and 443.
func ValidateSitePorts(p SitePorts, allowed func(int) bool) (SitePorts, error) {
	if !p.HTTPEnabled {
		p.HTTPPorts = []int{}
	}
	if !p.HTTPSEnabled {
		p.HTTPSPorts = []int{}
	}
	if p.HTTPEnabled && len(p.HTTPPorts) == 0 {
		p.HTTPPorts = []int{80}
	}
	if p.HTTPSEnabled && len(p.HTTPSPorts) == 0 {
		p.HTTPSPorts = []int{443}
	}
	if len(p.HTTPPorts)+len(p.HTTPSPorts) == 0 {
		return p, SiteError("NO_LISTENER")
	}
	seen := map[int]bool{}
	for _, list := range [][]int{p.HTTPPorts, p.HTTPSPorts} {
		for _, port := range list {
			if port < 1 || port > 65535 || seen[port] {
				return p, SiteError("INVALID_PORT")
			}
			seen[port] = true
			if port != 80 && port != 443 && (allowed == nil || !allowed(port)) {
				return p, SiteError("PORT_NOT_ALLOWED")
			}
		}
	}
	if p.ForceHTTPS && (len(p.HTTPPorts) == 0 || len(p.HTTPSPorts) == 0) {
		return p, SiteError("FORCE_HTTPS_REQUIRES_BOTH")
	}
	p.HTTPPorts, p.HTTPSPorts = slices.Clone(p.HTTPPorts), slices.Clone(p.HTTPSPorts)
	return p, nil
}

// SiteDisablePage maps the first disable reason to the node page. / R-SITE-12.
func SiteDisablePage(reasons []string) string {
	if len(reasons) == 0 {
		return ""
	}
	switch reasons[0] {
	case "PACKAGE_EXPIRED":
		return "package_expired"
	case "TRAFFIC_EXHAUSTED":
		return "traffic_exhausted"
	default:
		return "site_locked"
	}
}

// SiteRootDomain is the registrable domain (主域名) by the public suffix list;
// a wildcard counts as its parent. / R-PKG-12
func SiteRootDomain(domain string) string {
	d := strings.TrimPrefix(domain, "*.")
	if root, err := publicsuffix.EffectiveTLDPlusOne(d); err == nil {
		return root
	}
	return d
}
