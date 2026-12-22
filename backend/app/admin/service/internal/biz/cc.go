package biz

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	kerrors "github.com/go-kratos/kratos/v2/errors"

	"cdn-go/pkg/configbundle"
)

// CC 防护的匹配器、过滤器和规则组（§9.12、§8.10）。这里只放纯规则：匹配项和操作符
// 的组合、过滤器参数范围、规则引用关系。存储在 data 层，执行在节点 Lua（M7-02）。
// / CC matchers, filters and rule groups: pure validation only. R-CC-01, R-CC-05, R-CC-06

const (
	CCNameMaxRunes        = 64
	CCMaxConditions       = 20
	CCMaxValues           = 100
	CCMaxValueRunes       = 512
	CCMaxRegexRunes       = 256
	DefaultCCGroupRules   = 100
	DefaultRelatedMinimum = 10
	DefaultRelatedFactor  = 2
)

// Matcher fields. / §9.12 匹配项
const (
	CCFieldIP             = "ip"
	CCFieldHost           = "host"
	CCFieldURI            = "uri"
	CCFieldURIPath        = "uri_path"
	CCFieldHeader         = "header"
	CCFieldUniqueUA       = "unique_ua_count"
	CCField404Count       = "status_404_count"
	CCFieldMethod         = "method"
	CCFieldUA             = "ua"
	CCFieldReferer        = "referer"
	CCFieldCountry        = "country"
	CCFieldASN            = "asn"
	CCFieldProvince       = "province"
	CCFieldCity           = "city"
	CCFieldISP            = "isp"
	CCFieldHTTPVersion    = "http_version"
	CCFieldAcceptLanguage = "accept_language"
	CCFieldTLSFingerprint = "tls_fingerprint"
	CCFieldUniqueTLSFP    = "unique_tls_fingerprint_count"
)

// Matcher operators. / §9.12 操作符
const (
	CCOpEq          = "eq"
	CCOpNe          = "ne"
	CCOpGt          = "gt"
	CCOpContains    = "contains"
	CCOpNotContains = "not_contains"
	CCOpPrefix      = "prefix"
	CCOpSuffix      = "suffix"
	CCOpRegex       = "regex"
	CCOpNotRegex    = "not_regex"
	CCOpExists      = "exists"
	CCOpNotExists   = "not_exists"
	CCOpInCIDR      = "in_cidr"
	CCOpNotInCIDR   = "not_in_cidr"
)

// Filter types. / §9.12 过滤器
const (
	CCFilterRate        = "RATE"
	CCFilterJS          = "JS"
	CCFilterShield5     = "SHIELD5"
	CCFilterClick       = "CLICK"
	CCFilterClickSimple = "CLICK_SIMPLE"
	CCFilterSlide       = "SLIDE"
	CCFilterSlideSimple = "SLIDE_SIMPLE"
	CCFilterCaptcha     = "CAPTCHA"
	CCFilterRotate      = "ROTATE"
	CCFilterRedirect302 = "REDIRECT302"
	CCFilterURLAuth     = "URL_AUTH"
)

// CCFilterTypes lists the eleven filter types in display order.
var CCFilterTypes = []string{
	CCFilterRate, CCFilterJS, CCFilterShield5, CCFilterClick, CCFilterClickSimple,
	CCFilterSlide, CCFilterSlideSimple, CCFilterCaptcha, CCFilterRotate, CCFilterRedirect302, CCFilterURLAuth,
}

const (
	CCActionBlock  = "BLOCK"
	CCActionLog    = "LOG"
	CCModeContinue = "CONTINUE"
	CCModeStop     = "STOP"
)

// Node capabilities a matcher may need. / R-CC-06, R-CC-07
const (
	CCCapGeoRegion = configbundle.GeoRegionCapability
	CCCapGeoASN    = "geo.asn"
	CCCapTLSFP     = configbundle.TLSFingerprintCapability
)

// CCCondition is one "且" member of a matcher. Several values mean "any of"
// for positive operators and "none of" for negated ones.
type CCCondition struct {
	Field  string   `json:"field"`
	Key    string   `json:"key,omitempty"`
	Op     string   `json:"op"`
	Values []string `json:"values,omitempty"`
}

// CCRuleItem is one ordered rule of a rule group. / R-CC-01
type CCRuleItem struct {
	MatcherID uint64 `json:"matcher_id"`
	Filter1ID uint64 `json:"filter1_id"`
	Filter2ID uint64 `json:"filter2_id,omitempty"`
	Action    string `json:"action"`
	MatchMode string `json:"match_mode"`
	Enabled   bool   `json:"enabled"`
}

func CCError(reason string) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("CC_"+reason, "CC 规则对象不存在")
	case "NAME_TAKEN":
		return kerrors.Conflict("CC_"+reason, "已有同名对象")
	case "INVALID_NAME":
		return kerrors.BadRequest("CC_"+reason, "名称不能为空，且不超过 64 个字符")
	case "IN_USE":
		return kerrors.Conflict("CC_"+reason, "对象正被规则组或网站引用，不能删除")
	case "MUST_DISABLE_FIRST":
		return kerrors.Conflict("CC_"+reason, "请先停用后再删除")
	case "BUILTIN_PROTECTED":
		return kerrors.Forbidden("CC_"+reason, "内置规则组不能删除")
	case "SYSTEM_READONLY":
		return kerrors.Forbidden("CC_"+reason, "系统级对象只能由管理员修改")
	case "QUOTA_EXCEEDED":
		return kerrors.Forbidden("CC_"+reason, "数量已达上限")
	case "RULE_LIMIT":
		return kerrors.BadRequest("CC_"+reason, "规则组的规则数超过上限")
	case "CONFLICT_REVISION":
		return kerrors.Conflict("CC_"+reason, "对象已被修改，请刷新后重试")
	case "INVALID_RULE_COUNT":
		return kerrors.BadRequest("CC_"+reason, "规则组至少需要一条规则")
	case "FILTER_TYPE_FIXED":
		return kerrors.BadRequest("CC_"+reason, "过滤器类型创建后不能修改")
	case "SECRET_REQUIRED":
		return kerrors.BadRequest("CC_"+reason, "URL 鉴权必须设置签名密钥")
	case "SECRET_INVALID":
		return kerrors.BadRequest("CC_"+reason, "签名密钥为 8～128 个可见字符，不能含空格")
	case "SECRET_NOT_ALLOWED":
		return kerrors.BadRequest("CC_"+reason, "只有 URL 鉴权过滤器有签名密钥")
	case "GROUP_UNUSABLE":
		return kerrors.BadRequest("CC_"+reason, "规则组不存在、已停用或不可用")
	case "CUSTOM_NOT_ALLOWED":
		return kerrors.Forbidden("CC_"+reason, "当前套餐没有自定义 CC 权限，只能选择内置规则组")
	case "RULE_REFERENCE":
		return kerrors.BadRequest("CC_"+reason, "规则引用的匹配器或过滤器不存在、已停用或不可用")
	}
	return kerrors.BadRequest("CC_"+reason, "请求无效")
}

// ccInvalid is a validation failure that tells the user what to fix.
func ccInvalid(reason, message string) error {
	return kerrors.BadRequest("CC_"+reason, message)
}

// CCSecretMin and CCSecretMax bound the URL authentication signing secret.
const (
	CCSecretMin = 8
	CCSecretMax = 128
)

// ValidCCSecret checks a URL authentication secret: visible ASCII only, so the signer
// and the node concatenate exactly the same bytes whatever the client's encoding. / §9.12
func ValidCCSecret(secret string) error {
	if len(secret) < CCSecretMin || len(secret) > CCSecretMax {
		return CCError("SECRET_INVALID")
	}
	for i := 0; i < len(secret); i++ {
		if secret[i] <= ' ' || secret[i] >= 0x7f {
			return CCError("SECRET_INVALID")
		}
	}
	return nil
}

// CCFilterSecretAAD binds a sealed secret to its filter so a ciphertext cannot be moved
// to another row. The same expression is in the key rotation inventory. / M2-08
func CCFilterSecretAAD(id uint64) string {
	return fmt.Sprintf("master:cc-filter:%d:secret", id)
}

func ValidCCName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > CCNameMaxRunes || strings.ContainsAny(n, "\r\n\t") {
		return "", CCError("INVALID_NAME")
	}
	return n, nil
}

var (
	ccHeaderName   = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_` + "`" + `|~-]{1,64}$`)
	ccMethodName   = regexp.MustCompile(`^[A-Z]{3,16}$`)
	ccCountryCode  = regexp.MustCompile(`^[A-Z]{2}$`)
	ccParamName    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,31}$`)
	ccStringOps    = []string{CCOpEq, CCOpNe, CCOpContains, CCOpNotContains, CCOpPrefix, CCOpSuffix, CCOpRegex, CCOpNotRegex, CCOpExists, CCOpNotExists}
	ccExactOps     = []string{CCOpEq, CCOpNe}
	ccCountOps     = []string{CCOpGt, CCOpEq, CCOpNe}
	ccIPOps        = []string{CCOpEq, CCOpNe, CCOpInCIDR, CCOpNotInCIDR}
	ccHTTPVersions = []string{"HTTP/1.0", "HTTP/1.1", "HTTP/2.0", "HTTP/3.0"}
)

// ccFieldOps is the operator set each field accepts.
var ccFieldOps = map[string][]string{
	CCFieldIP:             ccIPOps,
	CCFieldHost:           ccStringOps[:8],
	CCFieldURI:            ccStringOps[:8],
	CCFieldURIPath:        ccStringOps[:8],
	CCFieldHeader:         ccStringOps,
	CCFieldUniqueUA:       ccCountOps,
	CCField404Count:       ccCountOps,
	CCFieldMethod:         ccExactOps,
	CCFieldUA:             ccStringOps,
	CCFieldReferer:        ccStringOps,
	CCFieldCountry:        ccExactOps,
	CCFieldASN:            ccExactOps,
	CCFieldProvince:       ccExactOps,
	CCFieldCity:           ccExactOps,
	CCFieldISP:            ccExactOps,
	CCFieldHTTPVersion:    ccExactOps,
	CCFieldAcceptLanguage: ccStringOps,
	CCFieldTLSFingerprint: ccStringOps,
	CCFieldUniqueTLSFP:    ccCountOps,
}

func ccCountField(field string) bool {
	return field == CCFieldUniqueUA || field == CCField404Count || field == CCFieldUniqueTLSFP
}

// ValidateCCConditions checks a matcher's conditions and returns them in the
// stored (normalised) form. A matcher needs at least one condition.
func ValidateCCConditions(in []CCCondition) ([]CCCondition, error) {
	if len(in) == 0 || len(in) > CCMaxConditions {
		return nil, ccInvalid("INVALID_CONDITIONS", "匹配器需要 1～20 个条件")
	}
	out := make([]CCCondition, 0, len(in))
	for i, c := range in {
		n, err := normaliseCCCondition(c)
		if err != nil {
			return nil, ccInvalid("INVALID_CONDITIONS", "第 "+strconv.Itoa(i+1)+" 个条件无效："+ccReason(err))
		}
		out = append(out, n)
	}
	return out, nil
}

// ccReason unwraps the human message of a condition error.
func ccReason(err error) string {
	return kerrors.FromError(err).Message
}

func normaliseCCCondition(c CCCondition) (CCCondition, error) {
	ops, ok := ccFieldOps[c.Field]
	if !ok {
		return c, ccInvalid("INVALID_CONDITIONS", "不支持的匹配项")
	}
	if !slices.Contains(ops, c.Op) {
		return c, ccInvalid("INVALID_CONDITIONS", "该匹配项不支持此操作符")
	}
	out := CCCondition{Field: c.Field, Op: c.Op}
	if c.Field == CCFieldHeader {
		key := strings.TrimSpace(c.Key)
		if !ccHeaderName.MatchString(key) {
			return c, ccInvalid("INVALID_CONDITIONS", "请求头名只能包含字母、数字和常见符号，不超过 64 个字符")
		}
		out.Key = strings.ToLower(key)
	} else if strings.TrimSpace(c.Key) != "" {
		return c, ccInvalid("INVALID_CONDITIONS", "只有请求头匹配项需要填写头名")
	}
	values := make([]string, 0, len(c.Values))
	for _, v := range c.Values {
		v = strings.TrimSpace(v)
		if v != "" {
			values = append(values, v)
		}
	}
	if c.Op == CCOpExists || c.Op == CCOpNotExists {
		if len(values) != 0 {
			return c, ccInvalid("INVALID_CONDITIONS", "“存在/不存在”不需要填写匹配值")
		}
		return out, nil
	}
	if len(values) == 0 || len(values) > CCMaxValues {
		return c, ccInvalid("INVALID_CONDITIONS", "匹配值需要 1～100 个")
	}
	if ccCountField(c.Field) && len(values) != 1 {
		return c, ccInvalid("INVALID_CONDITIONS", "数量类匹配项只能填一个数值")
	}
	seen := map[string]bool{}
	for _, v := range values {
		nv, err := normaliseCCValue(c.Field, c.Op, v)
		if err != nil {
			return c, err
		}
		if !seen[nv] {
			seen[nv] = true
			out.Values = append(out.Values, nv)
		}
	}
	return out, nil
}

func normaliseCCValue(field, op, v string) (string, error) {
	if utf8.RuneCountInString(v) > CCMaxValueRunes || strings.ContainsAny(v, "\r\n\x00") {
		return "", ccInvalid("INVALID_CONDITIONS", "匹配值过长或含有换行")
	}
	switch {
	case op == CCOpRegex || op == CCOpNotRegex:
		if utf8.RuneCountInString(v) > CCMaxRegexRunes {
			return "", ccInvalid("INVALID_CONDITIONS", "正则表达式不超过 256 个字符")
		}
		if _, err := regexp.Compile(v); err != nil {
			return "", ccInvalid("INVALID_CONDITIONS", "正则表达式无效："+v)
		}
		return v, nil
	case field == CCFieldIP:
		if op == CCOpInCIDR || op == CCOpNotInCIDR {
			if p, err := netip.ParsePrefix(v); err == nil {
				return p.Masked().String(), nil
			}
		}
		a, err := netip.ParseAddr(v)
		if err != nil {
			return "", ccInvalid("INVALID_CONDITIONS", "IP 地址或网段格式错误："+v)
		}
		return a.Unmap().String(), nil
	case ccCountField(field):
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil || n > 1_000_000_000 {
			return "", ccInvalid("INVALID_CONDITIONS", "数量须为 0～1000000000 的整数")
		}
		return strconv.FormatUint(n, 10), nil
	case field == CCFieldMethod:
		m := strings.ToUpper(v)
		if !ccMethodName.MatchString(m) {
			return "", ccInvalid("INVALID_CONDITIONS", "请求方法格式错误："+v)
		}
		return m, nil
	case field == CCFieldCountry:
		c := strings.ToUpper(v)
		if !ccCountryCode.MatchString(c) {
			return "", ccInvalid("INVALID_CONDITIONS", "国家代码为两位字母："+v)
		}
		return c, nil
	case field == CCFieldASN:
		digits := strings.TrimPrefix(strings.ToUpper(v), "AS")
		n, err := strconv.ParseUint(digits, 10, 32)
		if err != nil || n == 0 {
			return "", ccInvalid("INVALID_CONDITIONS", "AS 号格式错误："+v)
		}
		return strconv.FormatUint(n, 10), nil
	case field == CCFieldHTTPVersion:
		upper := strings.ToUpper(v)
		switch upper {
		case "HTTP/2":
			upper = "HTTP/2.0"
		case "HTTP/3":
			upper = "HTTP/3.0"
		}
		if !slices.Contains(ccHTTPVersions, upper) {
			return "", ccInvalid("INVALID_CONDITIONS", "HTTP 版本只能是 HTTP/1.0、HTTP/1.1、HTTP/2.0 或 HTTP/3.0")
		}
		return upper, nil
	case field == CCFieldHost:
		return strings.ToLower(v), nil
	}
	return v, nil
}

// CCRequiredCapabilities lists the node capabilities the conditions need, so
// publishing can refuse nodes that lack them instead of ignoring the match. / R-CC-06, R-CC-07
func CCRequiredCapabilities(conds []CCCondition) []string {
	need := map[string]bool{}
	for _, c := range conds {
		switch c.Field {
		case CCFieldCountry, CCFieldProvince, CCFieldCity, CCFieldISP:
			need[CCCapGeoRegion] = true
		case CCFieldASN:
			need[CCCapGeoASN] = true
		case CCFieldTLSFingerprint, CCFieldUniqueTLSFP:
			need[CCCapTLSFP] = true
		}
	}
	out := make([]string, 0, len(need))
	for k := range need {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// CCFilterParams is the params_json of a filter; each type uses a subset and
// unknown keys are refused so a typo cannot silently weaken a rule.
type CCFilterParams struct {
	WindowSeconds   int    `json:"window_seconds,omitempty"`
	TotalThreshold  int    `json:"total_threshold,omitempty"`
	URLThreshold    int    `json:"url_threshold,omitempty"`
	AllowedFailures int    `json:"allowed_failures,omitempty"`
	Mode            string `json:"mode,omitempty"`
	SignParam       string `json:"sign_param,omitempty"`
	TimeParam       string `json:"time_param,omitempty"`
	MaxSkewSeconds  int    `json:"max_skew_seconds,omitempty"`
	MaxUses         int    `json:"max_uses,omitempty"`
	IPAuth          bool   `json:"ip_auth,omitempty"`
}

func ValidCCFilterType(t string) bool { return slices.Contains(CCFilterTypes, t) }

// ValidateCCFilter checks the params of a filter type and returns the stored JSON.
// URL_AUTH keeps its signing secret out of params; it is added with M7-03.
func ValidateCCFilter(filterType string, raw json.RawMessage) (json.RawMessage, error) {
	if !ValidCCFilterType(filterType) {
		return nil, ccInvalid("INVALID_FILTER", "不支持的过滤器类型")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	var p CCFilterParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, ccInvalid("INVALID_FILTER", "过滤器参数格式错误")
	}
	fail := func(msg string) (json.RawMessage, error) { return nil, ccInvalid("INVALID_FILTER", msg) }
	inRange := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	if !inRange(p.WindowSeconds, 1, 3600) {
		return fail("统计周期为 1～3600 秒")
	}
	if !inRange(p.AllowedFailures, 0, 100) {
		return fail("允许验证失败次数为 0～100")
	}
	switch filterType {
	case CCFilterRate:
		if !inRange(p.TotalThreshold, 0, 10_000_000) || !inRange(p.URLThreshold, 0, 10_000_000) {
			return fail("请求阈值为 0～10000000")
		}
		if p.TotalThreshold == 0 && p.URLThreshold == 0 {
			return fail("总请求阈值和同一 URL 阈值至少填写一个")
		}
		if p.AllowedFailures != 0 {
			return fail("请求频率过滤器没有验证失败次数")
		}
		if p.Mode != "" || p.SignParam != "" || p.TimeParam != "" || p.MaxSkewSeconds != 0 || p.MaxUses != 0 || p.IPAuth {
			return fail("请求频率过滤器只有统计周期和请求阈值")
		}
	case CCFilterURLAuth:
		if p.TotalThreshold != 0 || p.URLThreshold != 0 {
			return fail("URL 鉴权没有请求阈值")
		}
		if p.Mode != "A" && p.Mode != "B" {
			return fail("鉴权方式只能是 A 或 B")
		}
		if p.SignParam == "" {
			p.SignParam = "sign"
		}
		if !ccParamName.MatchString(p.SignParam) {
			return fail("签名参数名只能包含字母、数字和下划线")
		}
		if p.Mode == "A" {
			if p.TimeParam == "" {
				p.TimeParam = "t"
			}
			if !ccParamName.MatchString(p.TimeParam) || p.TimeParam == p.SignParam {
				return fail("时间戳参数名无效，且不能与签名参数名相同")
			}
		} else if p.TimeParam != "" {
			return fail("方式 B 没有单独的时间戳参数")
		}
		if !inRange(p.MaxSkewSeconds, 1, 2_592_000) {
			return fail("最大时间差为 1～2592000 秒")
		}
		if !inRange(p.MaxUses, 0, 1_000_000) {
			return fail("签名可用次数为 0～1000000，0 表示不限")
		}
	default:
		if p.TotalThreshold != 0 || p.URLThreshold != 0 || p.Mode != "" || p.SignParam != "" || p.TimeParam != "" || p.MaxSkewSeconds != 0 || p.MaxUses != 0 || p.IPAuth {
			return fail("该过滤器只有统计周期和允许验证失败次数")
		}
	}
	return json.Marshal(p)
}

// ValidateCCRuleShape checks one rule without touching the database. Whether
// the referenced matcher and filters exist and are usable is checked by the
// repository. / R-CC-01
func ValidateCCRuleShape(r CCRuleItem) error {
	if r.MatcherID == 0 || r.Filter1ID == 0 {
		return CCError("RULE_REFERENCE")
	}
	if r.Filter2ID != 0 && r.Filter2ID == r.Filter1ID {
		return ccInvalid("INVALID_RULE", "过滤器 2 不能与过滤器 1 相同")
	}
	if r.Action != CCActionBlock && r.Action != CCActionLog {
		return ccInvalid("INVALID_RULE", "动作只能是拉黑或仅记录")
	}
	if r.MatchMode != CCModeContinue && r.MatchMode != CCModeStop {
		return ccInvalid("INVALID_RULE", "匹配模式只能是继续下一条或停止匹配")
	}
	return nil
}

// CCRelatedCap is the per-user count cap of one related kind: the larger of the
// minimum and multiplier × the user's site count. / §14 资源配置
func CCRelatedCap(minimum, multiplier, sites uint64) uint64 {
	if multiplier != 0 && sites > ^uint64(0)/multiplier {
		return ^uint64(0)
	}
	return max(minimum, multiplier*sites)
}
