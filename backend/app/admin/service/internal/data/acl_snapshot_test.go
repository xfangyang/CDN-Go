package data

import (
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
)

// R-ACL-01: the node gets the rules in saved order with the default action; a disabled ACL is not sent.
func TestRACL01BundleKeepsOrderAndSkipsDisabled(t *testing.T) {
	row := &ent.Acl{ID: 3, DefaultAction: "DENY", Enabled: true, CreatedAt: time.Now()}
	rules := []*ent.AclRule{
		{Action: "ALLOW", Sort: 1, Conditions: []biz.CCCondition{{Field: "ip", Op: "in_cidr", Values: []string{"10.0.0.0/8"}}}},
		{Action: "DENY", Sort: 2, Conditions: []biz.CCCondition{{Field: "uri_path", Op: "prefix", Values: []string{"/admin"}}}},
	}
	got := aclBundlePolicy(row, rules)
	if got == nil || got.DefaultAction != "DENY" || len(got.Rules) != 2 || got.Rules[0].Action != "ALLOW" || got.Rules[1].Conditions[0].Field != "uri_path" {
		t.Fatalf("unexpected policy %+v", got)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("a stored ACL must satisfy the node contract: %v", err)
	}
	row.Enabled = false
	if aclBundlePolicy(row, rules) != nil {
		t.Fatal("a disabled ACL must not be sent to nodes")
	}
}
