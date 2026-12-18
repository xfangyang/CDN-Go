package biz

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// WAF 规则库：库里是有序规则，每条规则是“或”的条件组，组内“且”（§9.14、§8.10）。
// 这里只放纯规则：校验、订阅解析和供节点 Lua 对照的参考判定。存储在 data 层，执行在 Lua。
// 格式见 docs/specs/waf-rule-schema.md。 / WAF rule libraries: validation, subscription
// parsing and the reference decision the node Lua is held to. R-WAF-01, R-WAF-03

const (
	WAFActionPass    = "PASS"
	WAFActionObserve = "OBSERVE"
	WAFActionProtect = "PROTECT"

	WAFScopeGlobal = "GLOBAL"
	WAFScopeUser   = "USER"

	WAFSourceManual       = "MANUAL"
	WAFSourceSubscription = "SUBSCRIPTION"

	// §9.14 数量限制。
	WAFManualRuleLimit       = 50
	WAFSubscriptionRuleLimit = 5000
	WAFMaxGroups             = 10
	WAFMaxConditions         = 10
	// WAFMaxLibraries caps the libraries one customer may own (U-103).
	WAFMaxLibraries = 20

	WAFSubscriptionMaxBytes     = 8 << 20
	WAFSubscriptionMinInterval  = 5
	WAFSubscriptionMaxInterval  = 10080
	WAFSubscriptionDefaultEvery = 360

	wafMaxValue    = 1024
	wafMaxList     = 1000
	wafMaxRegex    = 512
	wafMaxLocation = 2048
	wafMaxKey      = 128
)

var wafActionCodes = map[string]string{"pass": WAFActionPass, "observe": WAFActionObserve, "protect": WAFActionProtect}

// WAFActionWire is the lower-case code of the subscription format and the node. / 订阅与节点用的小写代码
func WAFActionWire(action string) string { return strings.ToLower(action) }

// WAFCondition is one "且" member of a group.
type WAFCondition struct {
	Field     string   `json:"field"`
	Key       string   `json:"key,omitempty"`
	Op        string   `json:"op"`
	Value     WAFValue `json:"value,omitempty"`
	Transform []string `json:"transform,omitempty"`
}

// WAFValue reads as a string or an array of strings and is always written as an array. / 读入时字符串或数组均可，写出统一为数组
type WAFValue []string

func (v *WAFValue) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		var one string
		if err := json.Unmarshal(data, &one); err != nil {
			return err
		}
		*v = WAFValue{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return errors.New("value must be a string or an array of strings")
	}
	*v = many
	return nil
}

type WAFGroup struct {
	Matcher []WAFCondition `json:"matcher"`
}

// WAFActionConfig is what a protecting rule answers with.
type WAFActionConfig struct {
	Status   int    `json:"status,omitempty"`
	Location string `json:"location,omitempty"`
}

// WAFRule is one rule as stored, delivered and subscribed. Action is the wire code
// (pass, observe, protect) so one type serves the subscription and the node.
type WAFRule struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Enable        *bool           `json:"enable,omitempty"`
	Action        string          `json:"action"`
	ActionConfig  WAFActionConfig `json:"action_config"`
	MatcherGroups []WAFGroup      `json:"matcher_groups"`
}

func (r WAFRule) Enabled() bool { return r.Enable == nil || *r.Enable }

func WAFError(reason string) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("WAF_"+reason, "规则库不存在")
	case "NAME_TAKEN":
		return kerrors.Conflict("WAF_"+reason, "已有同名规则库")
	case "INVALID_NAME":
		return kerrors.BadRequest("WAF_"+reason, "名称不能为空，且不超过 64 个字符")
	case "IN_USE":
		return kerrors.Conflict("WAF_"+reason, "规则库正被网站引用，不能删除")
	case "SYSTEM_READONLY":
		return kerrors.Forbidden("WAF_"+reason, "全局规则库只能由管理员修改")
	case "BUILTIN_READONLY":
		return kerrors.Forbidden("WAF_"+reason, "预置规则库由发行包维护，不能修改或删除")
	case "SUBSCRIBED_READONLY":
		return kerrors.BadRequest("WAF_"+reason, "订阅规则库的规则来自订阅，不能手动编辑；清除订阅地址后才能手动编辑")
	case "QUOTA_EXCEEDED":
		return kerrors.Forbidden("WAF_"+reason, "规则库数量已达上限")
	case "RULE_LIMIT":
		return kerrors.BadRequest("WAF_"+reason, "规则数超过上限")
	case "CONFLICT_REVISION":
		return kerrors.Conflict("WAF_"+reason, "规则库已被修改，请刷新后重试")
	case "INVALID_SUBSCRIPTION":
		return kerrors.BadRequest("WAF_"+reason, "订阅地址不合法，或更新间隔不在 5 到 10080 分钟")
	case "NO_SUBSCRIPTION":
		return kerrors.BadRequest("WAF_"+reason, "规则库没有订阅地址")
	case "USER_SUBSCRIPTION":
		return kerrors.BadRequest("WAF_"+reason, "订阅只能用于全局规则库")
	case "UNUSABLE":
		return kerrors.BadRequest("WAF_"+reason, "规则库不存在或不可用")
	}
	return kerrors.BadRequest("WAF_"+reason, "请求无效")
}

func wafInvalid(index int, message string) error {
	if index > 0 {
		message = "第 " + strconv.Itoa(index) + " 条规则：" + message
	}
	return kerrors.BadRequest("WAF_INVALID_RULE", message)
}

// 字段分类。
var (
	wafTextFields = map[string]bool{"host": true, "scheme": true, "method": true, "uri": true, "path": true, "header": true, "arg": true,
		"cookie": true, "body": true, "country": true, "province": true, "city": true, "isp": true, "asn": true, "tls_fingerprint": true}
	wafKeyFields  = map[string]bool{"header": true, "arg": true, "cookie": true}
	wafTimeFields = map[string]bool{"date": true, "time": true, "weekday": true}
	wafTextOps    = []string{"eq", "ne", "contains", "not_contains", "prefix", "suffix", "regex", "not_regex", "exists", "not_exists", "gt", "lt", "in"}
	wafNumberOps  = []string{"eq", "ne", "gt", "lt", "in", "exists", "not_exists"}
	wafIPOps      = []string{"eq", "ne", "in", "in_cidr", "exists", "not_exists"}
	wafTimeOps    = []string{"eq", "ne", "gt", "lt", "in"}
	wafTransforms = []string{"lower", "url_decode", "length"}

	wafIDPattern   = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)
	wafDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	wafTimePattern = regexp.MustCompile(`^\d{2}:\d{2}:\d{2}$`)
)

func hasControl(text string) bool {
	for _, r := range text {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// ValidateWAFCondition checks and normalises one condition: the value always becomes a list.
func ValidateWAFCondition(c WAFCondition) (WAFCondition, error) {
	out := WAFCondition{Field: c.Field, Op: c.Op, Key: c.Key}
	switch {
	case wafTextFields[c.Field], c.Field == "ip", wafTimeFields[c.Field]:
	default:
		return out, errors.New("不支持的匹配项：" + c.Field)
	}
	if wafKeyFields[c.Field] {
		if c.Key == "" || len(c.Key) > wafMaxKey || hasControl(c.Key) {
			return out, errors.New("匹配项 " + c.Field + " 需要名称（不超过 128 个字符）")
		}
	} else if c.Key != "" {
		return out, errors.New("匹配项 " + c.Field + " 不需要名称")
	}
	if len(c.Transform) > len(wafTransforms) {
		return out, errors.New("转换过多")
	}
	for i, t := range c.Transform {
		if !slices.Contains(wafTransforms, t) || slices.Contains(c.Transform[:i], t) {
			return out, errors.New("不支持的转换：" + t)
		}
		if t == "length" && i != len(c.Transform)-1 {
			return out, errors.New("转换“长度”必须放在最后")
		}
	}
	numeric := len(c.Transform) > 0 && c.Transform[len(c.Transform)-1] == "length"
	if len(c.Transform) > 0 && !wafTextFields[c.Field] {
		return out, errors.New("匹配项 " + c.Field + " 不支持转换")
	}
	out.Transform = slices.Clone(c.Transform)
	var allowed []string
	switch {
	case numeric:
		allowed = wafNumberOps
	case c.Field == "ip":
		allowed = wafIPOps
	case wafTimeFields[c.Field]:
		allowed = wafTimeOps
	default:
		allowed = wafTextOps
	}
	if !slices.Contains(allowed, c.Op) {
		return out, errors.New("匹配项 " + c.Field + " 不支持操作符 " + c.Op)
	}
	if c.Op == "exists" || c.Op == "not_exists" {
		if len(c.Value) != 0 {
			return out, errors.New("“存在”和“不存在”不需要值")
		}
		return out, nil
	}
	limit := 1
	if c.Op == "in" || c.Op == "in_cidr" {
		limit = wafMaxList
	}
	if len(c.Value) < 1 || len(c.Value) > limit {
		return out, errors.New("值的个数不合法")
	}
	for _, v := range c.Value {
		if len(v) > wafMaxValue || !utf8.ValidString(v) {
			return out, errors.New("值过长或不是有效文本")
		}
		if err := validateWAFValue(c, v, numeric); err != nil {
			return out, err
		}
	}
	out.Value = slices.Clone(c.Value)
	return out, nil
}

func validateWAFValue(c WAFCondition, v string, numeric bool) error {
	switch {
	case c.Op == "regex" || c.Op == "not_regex":
		if len(v) > wafMaxRegex {
			return errors.New("正则超过 512 个字符")
		}
		if _, err := regexp.Compile(v); err != nil {
			return errors.New("正则无法编译")
		}
	case numeric:
		if n, err := strconv.ParseInt(v, 10, 64); err != nil || n < 0 {
			return errors.New("长度必须是非负整数")
		}
	case c.Op == "in_cidr" || c.Field == "ip":
		if _, err := netip.ParsePrefix(v); err != nil {
			if _, err = netip.ParseAddr(v); err != nil {
				return errors.New("不是有效的 IP 或 IP 段：" + v)
			}
		} else if c.Op != "in_cidr" {
			return errors.New("这里只能写 IP，不能写 IP 段")
		}
	case c.Field == "date":
		if _, err := time.Parse("2006-01-02", v); err != nil || !wafDatePattern.MatchString(v) {
			return errors.New("日期格式应为 YYYY-MM-DD")
		}
	case c.Field == "time":
		if _, err := time.Parse("15:04:05", v); err != nil || !wafTimePattern.MatchString(v) {
			return errors.New("时间格式应为 HH:MM:SS")
		}
	case c.Field == "weekday":
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 7 || len(v) != 1 {
			return errors.New("星期应为 1（周一）到 7（周日）")
		}
	case c.Op == "gt" || c.Op == "lt":
		if !wafNumberPattern.MatchString(v) {
			return errors.New("大于、小于只能比较十进制数字")
		}
	}
	return nil
}

func validateWAFAction(index int, rule WAFRule) (string, WAFActionConfig, error) {
	action, ok := wafActionCodes[rule.Action]
	if !ok {
		return "", WAFActionConfig{}, wafInvalid(index, "动作只能是 pass、observe 或 protect")
	}
	cfg := rule.ActionConfig
	if action != WAFActionProtect {
		if cfg != (WAFActionConfig{}) {
			return "", cfg, wafInvalid(index, "只有防护处理可以配置应答")
		}
		return action, cfg, nil
	}
	if cfg.Status == 0 {
		cfg.Status = 403
	}
	switch cfg.Status {
	case 403, 404, 444:
		if cfg.Location != "" {
			return "", cfg, wafInvalid(index, "只有跳转可以配置地址")
		}
	case 301, 302, 307:
		if err := validateWAFLocation(cfg.Location); err != nil {
			return "", cfg, wafInvalid(index, err.Error())
		}
	default:
		return "", cfg, wafInvalid(index, "应答状态码只能是 403、404、444、301、302、307")
	}
	return action, cfg, nil
}

func validateWAFLocation(location string) error {
	if location == "" || len(location) > wafMaxLocation || hasControl(location) || strings.ContainsAny(location, " \\") {
		return errors.New("跳转地址不能为空，不能含空白、反斜杠和控制字符，且不超过 2048 个字符")
	}
	if strings.HasPrefix(location, "/") && !strings.HasPrefix(location, "//") {
		return nil
	}
	u, err := url.Parse(location)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("跳转地址必须是以 / 开头的路径，或 http、https 地址")
	}
	return nil
}

// ValidateWAFRule checks and normalises one rule. index is its 1-based position for messages (0: none).
func ValidateWAFRule(index int, in WAFRule) (WAFRule, error) {
	if !wafIDPattern.MatchString(in.ID) {
		return in, wafInvalid(index, "规则编号只能含字母、数字和 ._:-，1 到 64 个字符")
	}
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 64 || hasControl(in.Name) {
		return in, wafInvalid(index, "名称不能为空，且不超过 64 个字符")
	}
	action, cfg, err := validateWAFAction(index, in)
	if err != nil {
		return in, err
	}
	if len(in.MatcherGroups) < 1 || len(in.MatcherGroups) > WAFMaxGroups {
		return in, wafInvalid(index, "条件组数量应为 1 到 10")
	}
	out := WAFRule{ID: in.ID, Name: in.Name, Enable: in.Enable, Action: WAFActionWire(action), ActionConfig: cfg}
	if out.Enable == nil {
		on := true
		out.Enable = &on
	}
	for _, group := range in.MatcherGroups {
		if len(group.Matcher) < 1 || len(group.Matcher) > WAFMaxConditions {
			return in, wafInvalid(index, "每个条件组的条件数量应为 1 到 10")
		}
		conds := make([]WAFCondition, 0, len(group.Matcher))
		for _, c := range group.Matcher {
			norm, err := ValidateWAFCondition(c)
			if err != nil {
				return in, wafInvalid(index, err.Error())
			}
			conds = append(conds, norm)
		}
		out.MatcherGroups = append(out.MatcherGroups, WAFGroup{Matcher: conds})
	}
	return out, nil
}

// ValidateWAFRules checks a library's rules: ids unique, at most limit rules. Manual rules
// without an id are given m1, m2, … by position.
func ValidateWAFRules(in []WAFRule, limit int, generateIDs bool) ([]WAFRule, error) {
	if len(in) > limit {
		return nil, WAFError("RULE_LIMIT")
	}
	seen := make(map[string]bool, len(in))
	out := make([]WAFRule, 0, len(in))
	for i, rule := range in {
		if generateIDs && rule.ID == "" {
			rule.ID = "m" + strconv.Itoa(i+1)
		}
		norm, err := ValidateWAFRule(i+1, rule)
		if err != nil {
			return nil, err
		}
		if seen[norm.ID] {
			return nil, wafInvalid(i+1, "规则编号重复："+norm.ID)
		}
		seen[norm.ID] = true
		out = append(out, norm)
	}
	return out, nil
}

// WAFSubscription is the document a subscription URL serves.
type WAFSubscription struct {
	Version     int       `json:"version"`
	GeneratedAt string    `json:"generated_at"`
	Rules       []WAFRule `json:"rules"`
}

// ParseWAFSubscription reads and validates a subscription: at most 8 MB, 5000 rules, no unknown
// fields, every rule valid. One bad rule refuses the whole document. / §9.14
func ParseWAFSubscription(data []byte) ([]WAFRule, error) {
	if len(data) > WAFSubscriptionMaxBytes {
		return nil, errors.New("订阅内容超过 8 MB")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var doc WAFSubscription
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("订阅不是有效的规则 JSON：%w", err)
	}
	if decoder.More() {
		return nil, errors.New("订阅内容在 JSON 之后还有多余内容")
	}
	if doc.Version != 1 {
		return nil, errors.New("订阅 version 必须为 1")
	}
	if doc.GeneratedAt != "" {
		if _, err := time.Parse(time.RFC3339, doc.GeneratedAt); err != nil {
			return nil, errors.New("订阅 generated_at 不是 RFC 3339 时间")
		}
	}
	if len(doc.Rules) > WAFSubscriptionRuleLimit {
		return nil, errors.New("订阅规则超过 5000 条")
	}
	rules, err := ValidateWAFRules(doc.Rules, WAFSubscriptionRuleLimit, false)
	if err != nil {
		return nil, errors.New(kerrors.FromError(err).Message)
	}
	return rules, nil
}

// ValidWAFInterval reports whether an update interval is in range.
func ValidWAFInterval(minutes uint32) bool {
	return minutes >= WAFSubscriptionMinInterval && minutes <= WAFSubscriptionMaxInterval
}

// WAFAutoBan is the 攻击自动封禁 setting of a site. / §9.14, R-WAF-03
type WAFAutoBan struct {
	Enabled       bool `json:"enabled"`
	WindowSeconds int  `json:"window_seconds"`
	Threshold     int  `json:"threshold"`
	BanSeconds    int  `json:"ban_seconds"`
}

func DefaultWAFAutoBan() WAFAutoBan {
	return WAFAutoBan{WindowSeconds: 60, Threshold: 20, BanSeconds: 600}
}

func ValidateWAFAutoBan(a WAFAutoBan) error {
	if a.WindowSeconds < 10 || a.WindowSeconds > 3600 || a.Threshold < 1 || a.Threshold > 100000 || a.BanSeconds < 10 || a.BanSeconds > 86400 {
		return kerrors.BadRequest("WAF_INVALID_AUTO_BAN", "自动封禁：统计窗口 10 到 3600 秒，阈值 1 到 100000，封禁时长 10 到 86400 秒")
	}
	return nil
}

// ---- reference decision ----

// WAFRequest are the request facts a rule reads. Multi-valued facts hold every occurrence.
type WAFRequest struct {
	Host, Scheme, Method, URI, Path, Body string
	IP, Country, Province, City, ISP, ASN string
	TLSFingerprint                        string
	Headers, Args, Cookies                map[string][]string
	Now                                   time.Time
}

func (r WAFRequest) candidates(c WAFCondition) []string {
	one := func(v string) []string {
		if v == "" {
			return nil
		}
		return []string{v}
	}
	switch c.Field {
	case "host":
		return one(asciiLower(r.Host))
	case "scheme":
		return one(r.Scheme)
	case "method":
		return one(asciiUpper(r.Method))
	case "uri":
		return one(r.URI)
	case "path":
		return one(r.Path)
	case "header":
		return nonEmpty(r.Headers[strings.ToLower(c.Key)])
	case "arg":
		return nonEmpty(r.Args[c.Key])
	case "cookie":
		return nonEmpty(r.Cookies[c.Key])
	case "body":
		return one(r.Body)
	case "ip":
		return one(r.IP)
	case "country":
		return one(asciiUpper(r.Country))
	case "province":
		return one(r.Province)
	case "city":
		return one(r.City)
	case "isp":
		return one(r.ISP)
	case "asn":
		return one(r.ASN)
	case "tls_fingerprint":
		return one(r.TLSFingerprint)
	case "date":
		return one(r.Now.UTC().Format("2006-01-02"))
	case "time":
		return one(r.Now.UTC().Format("15:04:05"))
	case "weekday":
		day := int(r.Now.UTC().Weekday())
		if day == 0 {
			day = 7
		}
		return one(strconv.Itoa(day))
	}
	return nil
}

// asciiLower and asciiUpper change only ASCII letters, as the node does: Lua's string.lower is
// not Unicode aware, and one rule must decide the same on both sides.
func asciiLower(text string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return r
	}, text)
}

func asciiUpper(text string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r - 32
		}
		return r
	}, text)
}

func nonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func wafTransform(value string, steps []string) string {
	for _, step := range steps {
		switch step {
		case "lower":
			value = asciiLower(value)
		case "url_decode":
			if decoded, err := url.PathUnescape(strings.ReplaceAll(value, "+", " ")); err == nil {
				value = decoded
			}
		case "length":
			value = strconv.Itoa(len(value))
		}
	}
	return value
}

var wafNumberPattern = regexp.MustCompile(`^[+-]?\d+(\.\d+)?$`)

// wafNumber reads plain decimals only, so that hex and exponent forms mean the same on the node.
func wafNumber(text string) (float64, bool) {
	if !wafNumberPattern.MatchString(text) {
		return 0, false
	}
	n, err := strconv.ParseFloat(text, 64)
	return n, err == nil && !math.IsInf(n, 0)
}

func wafSameIP(got, want string) bool {
	a, errA := netip.ParseAddr(got)
	b, errB := netip.ParseAddr(want)
	return errA == nil && errB == nil && a.Unmap() == b.Unmap()
}

// wafHolds is the positive form of an operator on one candidate.
func wafHolds(c WAFCondition, got string) bool {
	one := func(want string) bool {
		switch c.Op {
		case "eq", "ne", "in":
			if c.Field == "ip" {
				return wafSameIP(got, want)
			}
			return got == want
		case "contains", "not_contains":
			return strings.Contains(got, want)
		case "prefix":
			return strings.HasPrefix(got, want)
		case "suffix":
			return strings.HasSuffix(got, want)
		case "regex", "not_regex":
			re, err := regexp.Compile(want)
			return err == nil && re.MatchString(got)
		case "gt", "lt":
			if c.Field == "date" || c.Field == "time" {
				return (c.Op == "gt" && got > want) || (c.Op == "lt" && got < want)
			}
			a, okA := wafNumber(got)
			b, okB := wafNumber(want)
			return okA && okB && ((c.Op == "gt" && a > b) || (c.Op == "lt" && a < b))
		case "in_cidr":
			addr, err := netip.ParseAddr(got)
			if err != nil {
				return false
			}
			if p, err := netip.ParsePrefix(want); err == nil {
				return p.Contains(addr.Unmap()) || p.Contains(addr)
			}
			return wafSameIP(got, want)
		}
		return false
	}
	for _, want := range c.Value {
		if one(want) {
			return true
		}
	}
	return false
}

// MatchWAFCondition reports whether one condition holds. Several candidate values (repeated
// parameters) mean "any" for a positive operator and "none" for a negated one.
func MatchWAFCondition(c WAFCondition, req WAFRequest) bool {
	values := req.candidates(c)
	switch c.Op {
	case "exists":
		return len(values) > 0
	case "not_exists":
		return len(values) == 0
	}
	any := false
	for _, v := range values {
		if wafHolds(c, wafTransform(v, c.Transform)) {
			any = true
			break
		}
	}
	switch c.Op {
	case "ne", "not_contains", "not_regex":
		return !any
	}
	return any
}

// MatchWAFRule reports whether any group holds ("或"); a group holds when every condition does ("且").
func MatchWAFRule(rule WAFRule, req WAFRequest) bool {
	for _, group := range rule.MatcherGroups {
		ok := len(group.Matcher) > 0
		for _, c := range group.Matcher {
			if !MatchWAFCondition(c, req) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
