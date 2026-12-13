package biz

import (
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
	case "DNS_API_UNSUPPORTED":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "DNS API 验证暂未开放，请先使用 HTTP 验证")
	case "INVALID_DOMAINS":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "证书域名无效或超过 100 个")
	case "DOMAIN_NOT_SERVED":
		return kerrors.BadRequest("CERTIFICATE_"+reason, "HTTP 验证要求域名属于本账号的网站")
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
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 500 {
		s = s[:500]
	}
	return s
}
