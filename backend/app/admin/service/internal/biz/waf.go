package biz

import (
	"errors"

	"cdn-go/pkg/wafcore"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// WAF 规则库：库里是有序规则，每条规则是“或”的条件组，组内“且”（§9.14、§8.10）。
// 规则格式、校验、订阅解析和参考判定在 pkg/wafrule（主控与 Agent 共用）；这里是主控的
// 库级常量与错误。格式见 docs/specs/waf-rule-schema.md。 / R-WAF-01, R-WAF-03

const (
	WAFActionPass    = wafcore.ActionPass
	WAFActionObserve = wafcore.ActionObserve
	WAFActionProtect = wafcore.ActionProtect

	WAFScopeGlobal = "GLOBAL"
	WAFScopeUser   = "USER"

	WAFSourceManual       = "MANUAL"
	WAFSourceSubscription = "SUBSCRIPTION"

	// §9.14 数量限制。
	WAFManualRuleLimit       = 50
	WAFSubscriptionRuleLimit = wafcore.SubscriptionRuleLimit
	WAFMaxGroups             = wafcore.MaxGroups
	WAFMaxConditions         = wafcore.MaxConditions
	// WAFMaxLibraries caps the libraries one customer may own (U-103).
	WAFMaxLibraries = 20
	// WAFMaxSiteLibraries and WAFMaxSiteAllow cap what one site selects and allows. / M7-10
	WAFMaxSiteLibraries = 20
	WAFMaxSiteAllow     = 100

	WAFSubscriptionMaxBytes     = wafcore.SubscriptionMaxBytes
	WAFSubscriptionMinInterval  = wafcore.SubscriptionMinInterval
	WAFSubscriptionMaxInterval  = wafcore.SubscriptionMaxInterval
	WAFSubscriptionDefaultEvery = 360
)

type (
	WAFCondition    = wafcore.Condition
	WAFValue        = wafcore.Value
	WAFGroup        = wafcore.Group
	WAFActionConfig = wafcore.ActionConfig
	WAFRule         = wafcore.Rule
	WAFSubscription = wafcore.Subscription
	WAFAutoBan      = wafcore.AutoBan
	WAFRequest      = wafcore.Request
)

// WAFActionWire is the lower-case code of the subscription format and the node. / 订阅与节点用的小写代码
func WAFActionWire(action string) string { return wafcore.ActionWire(action) }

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

// wafRuleError turns a refused rule or setting into the API error; other errors pass through.
func wafRuleError(err error) error {
	var refused *wafcore.Error
	if errors.As(err, &refused) {
		if refused.Reason == "RULE_LIMIT" {
			return WAFError("RULE_LIMIT")
		}
		return kerrors.BadRequest("WAF_"+refused.Reason, refused.Message)
	}
	return err
}

func ValidateWAFCondition(c WAFCondition) (WAFCondition, error) {
	out, err := wafcore.ValidateCondition(c)
	return out, wafRuleError(err)
}

// ValidateWAFRule checks and normalises one rule. index is its 1-based position for messages (0: none).
func ValidateWAFRule(index int, in WAFRule) (WAFRule, error) {
	out, err := wafcore.ValidateRule(index, in)
	return out, wafRuleError(err)
}

// ValidateWAFRules checks a library's rules: ids unique, at most limit rules. Manual rules
// without an id are given m1, m2, … by position.
func ValidateWAFRules(in []WAFRule, limit int, generateIDs bool) ([]WAFRule, error) {
	out, err := wafcore.ValidateRules(in, limit, generateIDs)
	return out, wafRuleError(err)
}

// ParseWAFSubscription reads and validates a subscription: at most 8 MB, 5000 rules, no unknown
// fields, every rule valid. One bad rule refuses the whole document. / §9.14
func ParseWAFSubscription(data []byte) ([]WAFRule, error) { return wafcore.ParseSubscription(data) }

// ValidWAFInterval reports whether an update interval is in range.
func ValidWAFInterval(minutes uint32) bool { return wafcore.ValidInterval(minutes) }

func DefaultWAFAutoBan() WAFAutoBan { return wafcore.DefaultAutoBan() }

func ValidateWAFAutoBan(a WAFAutoBan) error { return wafRuleError(wafcore.ValidateAutoBan(a)) }

func MatchWAFCondition(c WAFCondition, req WAFRequest) bool { return wafcore.MatchCondition(c, req) }

func MatchWAFRule(rule WAFRule, req WAFRequest) bool { return wafcore.MatchRule(rule, req) }
