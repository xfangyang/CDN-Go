package data

import (
	"context"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/aclrule"
	"cdn-go/pkg/configbundle"
)

func bundleConditions(in []biz.CCCondition) []configbundle.Condition {
	out := make([]configbundle.Condition, 0, len(in))
	for _, c := range in {
		out = append(out, configbundle.Condition{Field: c.Field, Key: c.Key, Op: c.Op, Values: append([]string{}, c.Values...)})
	}
	return out
}

// aclBundlePolicy projects an ACL and its ordered rules. A disabled ACL is not
// enforced, so it yields nil. / R-ACL-01
func aclBundlePolicy(row *ent.Acl, rules []*ent.AclRule) *configbundle.ACLPolicy {
	if !row.Enabled {
		return nil
	}
	out := &configbundle.ACLPolicy{DefaultAction: string(row.DefaultAction), Rules: make([]configbundle.ACLRule, 0, len(rules))}
	for _, rule := range rules {
		out.Rules = append(out.Rules, configbundle.ACLRule{Conditions: bundleConditions(rule.Conditions), Action: string(rule.Action)})
	}
	return out
}

// siteACLPolicy loads the ACL a site refers to for the node bundle.
func siteACLPolicy(ctx context.Context, c *ent.Client, id uint64) (*configbundle.ACLPolicy, error) {
	row, err := c.Acl.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !row.Enabled {
		return nil, nil
	}
	rules, err := c.AclRule.Query().Where(aclrule.ACLIDEQ(id)).Order(ent.Asc(aclrule.FieldSort), ent.Asc(aclrule.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	return aclBundlePolicy(row, rules), nil
}
