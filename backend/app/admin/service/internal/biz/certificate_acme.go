package biz

import (
	"errors"
	"net/mail"
	"slices"
	"strings"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// CertificateIssueTask issues or renews one ACME certificate. / §13
const CertificateIssueTask = "CERT_ISSUE"

// ACMEHTTPTokenTask is the node task that serves an HTTP-01 response.
const ACMEHTTPTokenTask = "ACME_HTTP_TOKEN"

const (
	// MaxACMEDomains bounds one order (Let's Encrypt allows 100 names).
	MaxACMEDomains = 100
	// MaxACMEAttempts stops automatic retries; the user checks DNS and
	// retries by hand. / §13
	MaxACMEAttempts = 5
)

// ACMEError maps ACME issuance failures to stable reasons.
func ACMEError(reason string) error {
	switch reason {
	case "ISSUING":
		return kerrors.Conflict("CERTIFICATE_"+reason, "证书正在签发，请稍后再试")
	case "ACME_NOT_CONFIGURED":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "管理员尚未配置 ACME 账号邮箱（ZeroSSL 还需要 EAB）")
	case "WILDCARD_NEEDS_DNS":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "通配符证书只能用 DNS API 验证")
	case "INVALID_DNS_API":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "DNS API 不存在、已停用或不属于本账号")
	case "INVALID_DOMAINS":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "证书域名无效或超过 100 个")
	case "DOMAIN_NOT_SERVED":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "HTTP 验证要求域名属于本账号的网站")
	case "CNAME_NOT_READY":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "网站域名的 CNAME 尚未指向本套餐，请先完成解析")
	case "NO_DOMAINS":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "网站没有可申请证书的非通配符域名")
	case "NOT_ACME":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "只有 ACME 证书可以重新签发")
	default:
		return CertificateError(reason)
	}
}

// ValidACMEEmail accepts one bare address for the ACME account contact.
func ValidACMEEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s && len(s) <= 254
}

// ParseACMEDomains normalises an order's names. A wildcard needs DNS-01
// (R-CERT-03), so wildcardAllowed is true only with a DNS API.
func ParseACMEDomains(input []string, wildcardAllowed bool) ([]string, error) {
	out := make([]string, 0, len(input))
	for _, chunk := range input {
		for _, raw := range strings.Fields(chunk) {
			d, err := NormalizeSiteDomain(raw)
			if err != nil {
				return nil, ACMEError("INVALID_DOMAINS")
			}
			if d.IsWildcard && !wildcardAllowed {
				return nil, ACMEError("WILDCARD_NEEDS_DNS")
			}
			out = append(out, d.Domain)
		}
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) == 0 || len(out) > MaxACMEDomains {
		return nil, ACMEError("INVALID_DOMAINS")
	}
	return out, nil
}

// ACMEErrorSummary keeps a failure readable without remote bodies or secrets.
func ACMEErrorSummary(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	// Platform errors carry a sentence meant for people; keep only that.
	// 平台自身的错误只保存给人看的那句，不带内部编码。
	var known *kerrors.Error
	if errors.As(err, &known) && known.Message != "" {
		text = known.Message
	}
	s := strings.Join(strings.Fields(text), " ")
	if len(s) > 500 {
		s = s[:500]
	}
	return s
}

// SiteCertificateDomains are a site's names for a one-click certificate:
// every non-wildcard domain, sorted. / R-CERT-04
func SiteCertificateDomains(domains []string) []string {
	out := make([]string, 0, len(domains))
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSuffix(d, "."))
		if d != "" && !strings.HasPrefix(d, "*.") {
			out = append(out, d)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// CNAMEReady accepts a resolved canonical name equal to the package CNAME or
// its line name: resolvers follow the chain domain → package CNAME → line
// name, so either end proves the domain points at this package. / R-CERT-04
func CNAMEReady(canonical, packageCNAME, lineFQDN string) bool {
	c := strings.ToLower(strings.TrimSuffix(canonical, "."))
	return c != "" && (c == strings.ToLower(packageCNAME) || c == strings.ToLower(lineFQDN))
}
