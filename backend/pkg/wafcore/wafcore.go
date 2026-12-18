// Package wafcore is the WAF rule format of §9.14: the rule types, their validation, the
// subscription document and the reference decision the node Lua is held to. The master and the
// Agent share it (the config bundle carries rules), so it knows nothing of storage. / R-WAF-01
// 格式见 docs/specs/waf-rule-schema.md。
package wafcore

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
)

const (
	ActionPass    = "PASS"
	ActionObserve = "OBSERVE"
	ActionProtect = "PROTECT"

	// §9.14 数量限制。
	SubscriptionRuleLimit = 5000
	MaxGroups             = 10
	MaxConditions         = 10

	SubscriptionMaxBytes    = 8 << 20
	SubscriptionMinInterval = 5
	SubscriptionMaxInterval = 10080

	wafMaxValue    = 1024
	wafMaxList     = 1000
	wafMaxRegex    = 512
	wafMaxLocation = 2048
	wafMaxKey      = 128
)

var wafActionCodes = map[string]string{"pass": ActionPass, "observe": ActionObserve, "protect": ActionProtect}

// ActionWire is the lower-case code of the subscription format and the node. / 订阅与节点用的小写代码
func ActionWire(action string) string { return strings.ToLower(action) }

// Condition is one "且" member of a group.
type Condition struct {
	Field     string   `json:"field"`
	Key       string   `json:"key,omitempty"`
	Op        string   `json:"op"`
	Value     Value    `json:"value,omitempty"`
	Transform []string `json:"transform,omitempty"`
}

// Value reads as a string or an array of strings and is always written as an array. / 读入时字符串或数组均可，写出统一为数组
type Value []string

func (v *Value) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		var one string
		if err := json.Unmarshal(data, &one); err != nil {
			return err
		}
		*v = Value{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return errors.New("value must be a string or an array of strings")
	}
	*v = many
	return nil
}

type Group struct {
	Matcher []Condition `json:"matcher"`
}

// ActionConfig is what a protecting rule answers with.
type ActionConfig struct {
	Status   int    `json:"status,omitempty"`
	Location string `json:"location,omitempty"`
}

// Rule is one rule as stored, delivered and subscribed. Action is the wire code
// (pass, observe, protect) so one type serves the subscription and the node.
type Rule struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Enable        *bool        `json:"enable,omitempty"`
	Action        string       `json:"action"`
	ActionConfig  ActionConfig `json:"action_config"`
	MatcherGroups []Group      `json:"matcher_groups"`
}

func (r Rule) Enabled() bool { return r.Enable == nil || *r.Enable }

// Error is a refused rule or setting; Reason is a code the master turns into its own error.
type Error struct{ Reason, Message string }

func (e *Error) Error() string { return e.Message }

func wafInvalid(index int, message string) error {
	if index > 0 {
		message = "第 " + strconv.Itoa(index) + " 条规则：" + message
	}
	return &Error{Reason: "INVALID_RULE", Message: message}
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

// ValidateCondition checks and normalises one condition: the value always becomes a list.
func ValidateCondition(c Condition) (Condition, error) {
	out := Condition{Field: c.Field, Op: c.Op, Key: c.Key}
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

func validateWAFValue(c Condition, v string, numeric bool) error {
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

func validateWAFAction(index int, rule Rule) (string, ActionConfig, error) {
	action, ok := wafActionCodes[rule.Action]
	if !ok {
		return "", ActionConfig{}, wafInvalid(index, "动作只能是 pass、observe 或 protect")
	}
	cfg := rule.ActionConfig
	if action != ActionProtect {
		if cfg != (ActionConfig{}) {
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

// ValidateRule checks and normalises one rule. index is its 1-based position for messages (0: none).
func ValidateRule(index int, in Rule) (Rule, error) {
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
	if len(in.MatcherGroups) < 1 || len(in.MatcherGroups) > MaxGroups {
		return in, wafInvalid(index, "条件组数量应为 1 到 10")
	}
	out := Rule{ID: in.ID, Name: in.Name, Enable: in.Enable, Action: ActionWire(action), ActionConfig: cfg}
	if out.Enable == nil {
		on := true
		out.Enable = &on
	}
	for _, group := range in.MatcherGroups {
		if len(group.Matcher) < 1 || len(group.Matcher) > MaxConditions {
			return in, wafInvalid(index, "每个条件组的条件数量应为 1 到 10")
		}
		conds := make([]Condition, 0, len(group.Matcher))
		for _, c := range group.Matcher {
			norm, err := ValidateCondition(c)
			if err != nil {
				return in, wafInvalid(index, err.Error())
			}
			conds = append(conds, norm)
		}
		out.MatcherGroups = append(out.MatcherGroups, Group{Matcher: conds})
	}
	return out, nil
}

// ValidateRules checks a library's rules: ids unique, at most limit rules. Manual rules
// without an id are given m1, m2, … by position.
func ValidateRules(in []Rule, limit int, generateIDs bool) ([]Rule, error) {
	if len(in) > limit {
		return nil, &Error{Reason: "RULE_LIMIT", Message: "规则数超过上限"}
	}
	seen := make(map[string]bool, len(in))
	out := make([]Rule, 0, len(in))
	for i, rule := range in {
		if generateIDs && rule.ID == "" {
			rule.ID = "m" + strconv.Itoa(i+1)
		}
		norm, err := ValidateRule(i+1, rule)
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

// Subscription is the document a subscription URL serves.
type Subscription struct {
	Version     int    `json:"version"`
	GeneratedAt string `json:"generated_at"`
	Rules       []Rule `json:"rules"`
}

// ParseSubscription reads and validates a subscription: at most 8 MB, 5000 rules, no unknown
// fields, every rule valid. One bad rule refuses the whole document. / §9.14
func ParseSubscription(data []byte) ([]Rule, error) {
	if len(data) > SubscriptionMaxBytes {
		return nil, errors.New("订阅内容超过 8 MB")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var doc Subscription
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
	if len(doc.Rules) > SubscriptionRuleLimit {
		return nil, errors.New("订阅规则超过 5000 条")
	}
	rules, err := ValidateRules(doc.Rules, SubscriptionRuleLimit, false)
	if err != nil {
		return nil, errors.New(err.Error())
	}
	return rules, nil
}

// ValidInterval reports whether an update interval is in range.
func ValidInterval(minutes uint32) bool {
	return minutes >= SubscriptionMinInterval && minutes <= SubscriptionMaxInterval
}

// AutoBan is the 攻击自动封禁 setting of a site. / §9.14, R-WAF-03
type AutoBan struct {
	Enabled       bool `json:"enabled"`
	WindowSeconds int  `json:"window_seconds"`
	Threshold     int  `json:"threshold"`
	BanSeconds    int  `json:"ban_seconds"`
}

func DefaultAutoBan() AutoBan {
	return AutoBan{WindowSeconds: 60, Threshold: 20, BanSeconds: 600}
}

func ValidateAutoBan(a AutoBan) error {
	if a.WindowSeconds < 10 || a.WindowSeconds > 3600 || a.Threshold < 1 || a.Threshold > 100000 || a.BanSeconds < 10 || a.BanSeconds > 86400 {
		return &Error{Reason: "INVALID_AUTO_BAN", Message: "自动封禁：统计窗口 10 到 3600 秒，阈值 1 到 100000，封禁时长 10 到 86400 秒"}
	}
	return nil
}

// ---- reference decision ----

// Request are the request facts a rule reads. Multi-valued facts hold every occurrence.
type Request struct {
	Host, Scheme, Method, URI, Path, Body string
	IP, Country, Province, City, ISP, ASN string
	TLSFingerprint                        string
	Headers, Args, Cookies                map[string][]string
	Now                                   time.Time
}

func (r Request) candidates(c Condition) []string {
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
func wafHolds(c Condition, got string) bool {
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

// MatchCondition reports whether one condition holds. Several candidate values (repeated
// parameters) mean "any" for a positive operator and "none" for a negated one.
func MatchCondition(c Condition, req Request) bool {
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

// MatchRule reports whether any group holds ("或"); a group holds when every condition does ("且").
func MatchRule(rule Rule, req Request) bool {
	for _, group := range rule.MatcherGroups {
		ok := len(group.Matcher) > 0
		for _, c := range group.Matcher {
			if !MatchCondition(c, req) {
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
