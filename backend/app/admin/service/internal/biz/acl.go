package biz

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// ACL：名称、默认动作、有序规则；每条规则是一组“且”条件加动作（§9.13、§8.10）。
// 这里只放纯规则：校验和按顺序决策的参考实现。存储在 data 层，节点执行在 Lua。
// / ACL ordered rules with a default action: validation and the first-match decision.
// R-ACL-01, R-ACL-02, R-ACL-03

const (
	ACLActionAllow = "ALLOW"
	ACLActionDeny  = "DENY"

	// DefaultACLRules is the cap of rules in one ACL; it follows the stream ACL default. / §14
	DefaultACLRules = 100
)

// ACLRuleItem is one ordered rule of an ACL. / R-ACL-01
type ACLRuleItem struct {
	Conditions []CCCondition `json:"conditions"`
	Action     string        `json:"action"`
}

func ACLError(reason string) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("ACL_"+reason, "ACL 不存在")
	case "NAME_TAKEN":
		return kerrors.Conflict("ACL_"+reason, "已有同名 ACL")
	case "INVALID_NAME":
		return kerrors.BadRequest("ACL_"+reason, "名称不能为空，且不超过 64 个字符")
	case "IN_USE":
		return kerrors.Conflict("ACL_"+reason, "ACL 正被网站引用，不能删除")
	case "SYSTEM_READONLY":
		return kerrors.Forbidden("ACL_"+reason, "系统级 ACL 只能由管理员修改")
	case "QUOTA_EXCEEDED":
		return kerrors.Forbidden("ACL_"+reason, "ACL 数量已达上限")
	case "RULE_LIMIT":
		return kerrors.BadRequest("ACL_"+reason, "ACL 的规则数超过上限")
	case "CONFLICT_REVISION":
		return kerrors.Conflict("ACL_"+reason, "ACL 已被修改，请刷新后重试")
	case "EMPTY_RULES":
		return kerrors.BadRequest("ACL_"+reason, "ACL 至少需要一条规则")
	case "INVALID_ACTION":
		return kerrors.BadRequest("ACL_"+reason, "动作只能是允许或拒绝")
	case "UNUSABLE":
		return kerrors.BadRequest("ACL_"+reason, "ACL 不存在、已停用或不可用")
	}
	return kerrors.BadRequest("ACL_"+reason, "请求无效")
}

func aclInvalid(message string) error { return kerrors.BadRequest("ACL_INVALID_RULE", message) }

func ValidACLAction(action string) bool { return action == ACLActionAllow || action == ACLActionDeny }

// ValidateACLRules checks the ordered rules: at least one, within the limit,
// each with valid conditions and an action. Count-type conditions need the CC
// sliding counters, which ACL does not have, so they are refused. / R-ACL-02
func ValidateACLRules(in []ACLRuleItem, limit uint64) ([]ACLRuleItem, error) {
	if len(in) == 0 {
		return nil, ACLError("EMPTY_RULES")
	}
	if uint64(len(in)) > limit {
		return nil, ACLError("RULE_LIMIT")
	}
	out := make([]ACLRuleItem, 0, len(in))
	for i, rule := range in {
		if !ValidACLAction(rule.Action) {
			return nil, ACLError("INVALID_ACTION")
		}
		for _, c := range rule.Conditions {
			if ccCountField(c.Field) {
				return nil, aclInvalid("第 " + strconv.Itoa(i+1) + " 条规则：ACL 不支持数量类匹配项")
			}
		}
		conds, err := ValidateCCConditions(rule.Conditions)
		if err != nil {
			return nil, aclInvalid("第 " + strconv.Itoa(i+1) + " 条规则：" + kerrors.FromError(err).Message)
		}
		out = append(out, ACLRuleItem{Conditions: conds, Action: rule.Action})
	}
	return out, nil
}

// ACLRequest are the request facts a condition reads. Headers use lower-case names.
type ACLRequest struct {
	IP                                          netip.Addr
	Host, URI, URIPath, Method, UA, Referer     string
	Country, ASN, Province, City, ISP           string
	HTTPVersion, AcceptLanguage, TLSFingerprint string
	Headers                                     map[string]string
}

func (r ACLRequest) value(c CCCondition) (string, bool) {
	var v string
	switch c.Field {
	case CCFieldIP:
		v = r.IP.Unmap().String()
		if !r.IP.IsValid() {
			v = ""
		}
	case CCFieldHost:
		v = strings.ToLower(r.Host)
	case CCFieldURI:
		v = r.URI
	case CCFieldURIPath:
		v = r.URIPath
	case CCFieldHeader:
		v = r.Headers[c.Key]
	case CCFieldMethod:
		v = strings.ToUpper(r.Method)
	case CCFieldUA:
		v = r.UA
	case CCFieldReferer:
		v = r.Referer
	case CCFieldCountry:
		v = strings.ToUpper(r.Country)
	case CCFieldASN:
		v = r.ASN
	case CCFieldProvince:
		v = r.Province
	case CCFieldCity:
		v = r.City
	case CCFieldISP:
		v = r.ISP
	case CCFieldHTTPVersion:
		v = r.HTTPVersion
	case CCFieldAcceptLanguage:
		v = r.AcceptLanguage
	case CCFieldTLSFingerprint:
		v = r.TLSFingerprint
	}
	return v, v != ""
}

// MatchACLConditions reports whether every condition holds ("且"). Several
// values mean "any of" for a positive operator and "none of" for a negated one.
// It is the reference the node Lua is checked against. / R-ACL-01
func MatchACLConditions(conds []CCCondition, req ACLRequest) bool {
	for _, c := range conds {
		if !matchACLCondition(c, req) {
			return false
		}
	}
	return len(conds) > 0
}

func matchACLCondition(c CCCondition, req ACLRequest) bool {
	got, present := req.value(c)
	switch c.Op {
	case CCOpExists:
		return present
	case CCOpNotExists:
		return !present
	}
	one := func(want string) bool {
		switch c.Op {
		case CCOpEq, CCOpNe:
			return got == want
		case CCOpContains, CCOpNotContains:
			return strings.Contains(got, want)
		case CCOpPrefix:
			return strings.HasPrefix(got, want)
		case CCOpSuffix:
			return strings.HasSuffix(got, want)
		case CCOpRegex, CCOpNotRegex:
			re, err := regexp.Compile(want)
			return err == nil && re.MatchString(got)
		case CCOpInCIDR, CCOpNotInCIDR:
			addr, err := netip.ParseAddr(got)
			if err != nil {
				return false
			}
			if p, err := netip.ParsePrefix(want); err == nil {
				return p.Contains(addr)
			}
			w, err := netip.ParseAddr(want)
			return err == nil && w == addr
		}
		return false
	}
	any := false
	for _, want := range c.Values {
		if one(want) {
			any = true
			break
		}
	}
	switch c.Op {
	case CCOpNe, CCOpNotContains, CCOpNotRegex, CCOpNotInCIDR:
		return !any
	}
	return any
}

// ACLDecision is the verdict for one request.
type ACLDecision struct {
	Action string
	// Rule is the 1-based rule that decided, 0 when the default action applied.
	Rule int
}

// DecideACL walks the rules in order; the first match decides, and a request
// that matches none gets the default action. A denial answers 403. / R-ACL-01
func DecideACL(rules []ACLRuleItem, defaultAction string, req ACLRequest) ACLDecision {
	for i, rule := range rules {
		if MatchACLConditions(rule.Conditions, req) {
			return ACLDecision{Action: rule.Action, Rule: i + 1}
		}
	}
	return ACLDecision{Action: defaultAction}
}

// ACLDenyStatus is the HTTP status of a denied request. / R-ACL-01
const ACLDenyStatus = 403
