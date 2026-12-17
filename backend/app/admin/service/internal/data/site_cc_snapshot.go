package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"

	kerrors "github.com/go-kratos/kratos/v2/errors"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/ccfilter"
	"cdn-go/app/admin/service/internal/data/ent/ccmatcher"
	"cdn-go/pkg/configbundle"
)

// First IDs of the rules and filters made from a site's challenge exceptions. They sit far
// above the database IDs, so counters of a group rule and an exception never share a key.
const (
	siteCCExceptionRuleBase   = 9_000_000_000_000_000_000
	siteCCExceptionFilterBase = 9_100_000_000_000_000_000
)

// siteCCGroup projects a rule group: its enabled rules with their matchers and filters, the
// URL_AUTH secrets opened. A rule whose matcher or filter has been disabled since is left out,
// as a disabled rule would be.
func (s SiteSnapshotSource) siteCCGroup(ctx context.Context, c *ent.Client, groupID uint64) (configbundle.CCGroup, error) {
	group := configbundle.CCGroup{Rules: []configbundle.CCRule{}}
	rules, err := ccGroupRules(ctx, c, groupID)
	if err != nil {
		return group, err
	}
	rows := rules[groupID]
	matcherIDs, filterIDs := []uint64{}, []uint64{}
	for _, row := range rows {
		matcherIDs = append(matcherIDs, row.MatcherID)
		filterIDs = append(filterIDs, row.Filter1ID)
		if row.Filter2ID != nil {
			filterIDs = append(filterIDs, *row.Filter2ID)
		}
	}
	matchers := map[uint64]*ent.CcMatcher{}
	filters := map[uint64]*ent.CcFilter{}
	if len(rows) > 0 {
		list, err := c.CcMatcher.Query().Where(ccmatcher.IDIn(matcherIDs...)).All(ctx)
		if err != nil {
			return group, err
		}
		for _, m := range list {
			matchers[m.ID] = m
		}
		fs, err := c.CcFilter.Query().Where(ccfilter.IDIn(filterIDs...)).All(ctx)
		if err != nil {
			return group, err
		}
		for _, f := range fs {
			filters[f.ID] = f
		}
	}
	for _, row := range rows {
		matcher, f1 := matchers[row.MatcherID], filters[row.Filter1ID]
		if !row.Enabled || matcher == nil || !matcher.Enabled || f1 == nil || !f1.Enabled {
			continue
		}
		rule := configbundle.CCRule{ID: strconv.FormatUint(row.ID, 10), Enabled: true, Action: row.Action.String(), MatchMode: row.MatchMode.String(),
			Matcher: configbundle.CCMatcher{Conditions: bundleConditions(matcher.Conditions)}}
		if rule.Filter1, err = s.siteCCFilter(f1); err != nil {
			return group, err
		}
		if row.Filter2ID != nil {
			f2 := filters[*row.Filter2ID]
			if f2 == nil || !f2.Enabled {
				continue
			}
			second, err := s.siteCCFilter(f2)
			if err != nil {
				return group, err
			}
			rule.Filter2 = &second
		}
		group.Rules = append(group.Rules, rule)
	}
	return group, nil
}

func (s SiteSnapshotSource) siteCCFilter(row *ent.CcFilter) (configbundle.CCFilter, error) {
	p := row.Params
	out := configbundle.CCFilter{ID: strconv.FormatUint(row.ID, 10), Type: row.Type.String(), Params: configbundle.CCFilterParams{
		WindowSeconds: p.WindowSeconds, AllowedFailures: p.AllowedFailures, TotalThreshold: p.TotalThreshold, URLThreshold: p.URLThreshold,
		Mode: p.Mode, SignParam: p.SignParam, TimeParam: p.TimeParam, MaxSkewSeconds: p.MaxSkewSeconds, MaxUses: p.MaxUses, IPAuth: p.IPAuth}}
	if row.SecretCiphertext != nil && *row.SecretCiphertext != "" {
		if s.Keys == nil {
			return out, kerrors.InternalServer("SITE_CC_KEYS_MISSING", "无法读取 URL 鉴权密钥")
		}
		plain, err := s.Keys.Open(biz.CCFilterSecretAAD(row.ID), *row.SecretCiphertext)
		if err != nil {
			return out, err
		}
		out.Params.Secret = string(plain)
		clear(plain)
	}
	return out, nil
}

// siteCCExceptions splits the custom rules: ALLOW and BLOCK decide at once on the node, the
// challenges become rules that run first in a group.
func siteCCExceptions(items []biz.SiteCCException) (decide []configbundle.CCException, first []configbundle.CCRule) {
	for i, e := range items {
		conditions := bundleConditions(e.Conditions)
		if e.Action == "ALLOW" || e.Action == "BLOCK" {
			decide = append(decide, configbundle.CCException{ID: strconv.Itoa(i + 1), Conditions: conditions, Action: e.Action})
			continue
		}
		first = append(first, configbundle.CCRule{
			ID: strconv.FormatUint(siteCCExceptionRuleBase+uint64(i), 10), Enabled: true, Action: "BLOCK", MatchMode: "STOP",
			Matcher: configbundle.CCMatcher{Conditions: conditions},
			Filter1: configbundle.CCFilter{ID: strconv.FormatUint(siteCCExceptionFilterBase+uint64(i), 10), Type: e.Action,
				Params: configbundle.CCFilterParams{WindowSeconds: 60, AllowedFailures: 3}},
		})
	}
	return decide, first
}

// siteCCPolicy builds the CC section of a site for the node bundle, with the capabilities the
// conditions of its rules need. The cookie key never leaves the master unsealed except here. / M7-05
func (s SiteSnapshotSource) siteCCPolicy(ctx context.Context, c *ent.Client, row *ent.Site, settings biz.SiteSettings) (*configbundle.CCPolicy, []string, error) {
	if row.CcGroupID == nil || row.CcKeyCiphertext == nil || s.Keys == nil {
		return nil, nil, nil
	}
	group, err := c.CcRuleGroup.Get(ctx, *row.CcGroupID)
	if ent.IsNotFound(err) || (err == nil && !group.Enabled) {
		return nil, nil, nil // A group switched off protects nothing; the site runs without CC.
	}
	if err != nil {
		return nil, nil, err
	}
	key, err := s.Keys.Open(biz.SiteCCKeyAAD(row.ID), *row.CcKeyCiphertext)
	if err != nil {
		return nil, nil, err
	}
	defer clear(key)
	cc := siteCCSettings(settings)
	decide, first := siteCCExceptions(cc.Exceptions)
	main, err := s.siteCCGroup(ctx, c, group.ID)
	if err != nil {
		return nil, nil, err
	}
	policy := &configbundle.CCPolicy{Key: string(key), WhitelistSeconds: cc.WhitelistSeconds, CookieDomain: cc.CookieDomain, BlockMode: cc.BlockMode,
		BanSeconds: cc.BanSeconds, Crawler: cc.Crawler, Whitelist: cc.Whitelist, Blacklist: cc.Blacklist, Exceptions: decide,
		Group: configbundle.CCGroup{Rules: append(append([]configbundle.CCRule{}, first...), main.Rules...)}}
	if cc.SwitchEnabled && row.CcSwitchGroupID != nil {
		other, err := c.CcRuleGroup.Get(ctx, *row.CcSwitchGroupID)
		if err != nil && !ent.IsNotFound(err) {
			return nil, nil, err
		}
		if err == nil && other.Enabled {
			rules, err := s.siteCCGroup(ctx, c, other.ID)
			if err != nil {
				return nil, nil, err
			}
			policy.Switch = &configbundle.CCSwitch{QPS: cc.SwitchQPS,
				Group: configbundle.CCGroup{Rules: append(append([]configbundle.CCRule{}, first...), rules.Rules...)}}
		}
	}
	policy.Digest, err = ccDigest(policy)
	if err != nil {
		return nil, nil, err
	}
	if err = policy.Validate(); err != nil {
		return nil, nil, kerrors.InternalServer("SITE_CC_INVALID", "网站 "+strconv.FormatUint(row.ID, 10)+" 的 CC 设置无法下发")
	}
	return policy, ccPolicyCapabilities(policy), nil
}

// ccDigest changes with any CC setting of the site, so editing them invalidates the
// verification cookies that were issued under the old ones. The key is not part of it.
func ccDigest(p *configbundle.CCPolicy) (string, error) {
	copy := *p
	copy.Key, copy.Digest = "", ""
	raw, err := json.Marshal(copy)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16]), nil
}

// ccPolicyCapabilities lists what a node must be able to do to run the policy: matching
// by region, ASN or TLS fingerprint needs the node's own data. The master refuses to publish
// to a node without it instead of ignoring the match. / R-CC-06, R-CC-07
func ccPolicyCapabilities(p *configbundle.CCPolicy) []string {
	var conditions []biz.CCCondition
	add := func(list []configbundle.Condition) {
		for _, c := range list {
			conditions = append(conditions, biz.CCCondition{Field: c.Field})
		}
	}
	for _, e := range p.Exceptions {
		add(e.Conditions)
	}
	groups := []configbundle.CCGroup{p.Group}
	if p.Switch != nil {
		groups = append(groups, p.Switch.Group)
	}
	for _, g := range groups {
		for _, r := range g.Rules {
			add(r.Matcher.Conditions)
		}
	}
	return biz.CCRequiredCapabilities(conditions)
}
