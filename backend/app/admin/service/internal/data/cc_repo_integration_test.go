//go:build integration

package data

import (
	"bytes"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/ccrulegroup"
	"cdn-go/pkg/crypto"

	"github.com/stretchr/testify/require"
)

// testKeyring is a fixed all-zero-ish key for tests only.
func testKeyring(t *testing.T) *crypto.Keyring {
	t.Helper()
	keys, err := crypto.NewKeyring("m703-test-only", map[string][]byte{"m703-test-only": bytes.Repeat([]byte{0x37}, 32)})
	require.NoError(t, err)
	return keys
}

func ccTestRepo(t *testing.T) (*m506Fixture, *CcRepo) {
	t.Helper()
	f := newM506(t)
	return f, NewCcRepo(NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes)), testKeyring(t))
}

func ccMatcherInput(name string) *pb.CcMatcher {
	return &pb.CcMatcher{Name: name, Enabled: true, Conditions: []*pb.CcCondition{{Field: "uri_path", Op: "prefix", Values: []string{"/api/"}}}}
}

func ccFilterInput(name string) *pb.CcFilter {
	return &pb.CcFilter{Name: name, Type: "SLIDE", Enabled: true, Params: &pb.CcFilterParams{WindowSeconds: 60, AllowedFailures: 3}}
}

func ccRule(matcher, filter1, filter2 uint64) *pb.CcRule {
	return &pb.CcRule{MatcherId: matcher, Filter1Id: filter1, Filter2Id: filter2, Action: "BLOCK", MatchMode: "STOP", Enabled: true}
}

// §9.12: the nine built-in groups appear once, and administrator edits to their
// thresholds survive another start.
func TestM701PostgresBuiltinGroupsSeedOnceAndKeepEdits(t *testing.T) {
	f, repo := ccTestRepo(t)
	require.NoError(t, repo.EnsureBuiltin(f.ctx))
	require.NoError(t, repo.EnsureBuiltin(f.ctx), "a second start adds nothing")

	groups, err := repo.ListRuleGroups(f.ctx, 0, &pb.ListCcRuleGroupsRequest{})
	require.NoError(t, err)
	require.Len(t, groups.Items, 9)
	require.Equal(t, "LOOSE", groups.Items[0].GetBuiltinCode())
	loose := groups.Items[0]
	require.Len(t, loose.Rules, 1)
	require.NotZero(t, loose.Rules[0].Filter2Id, "宽松: rate first, then slide verification")

	filters, err := repo.ListFilters(f.ctx, 0, &pb.ListCcFiltersRequest{})
	require.NoError(t, err)
	var rate *pb.CcFilter
	for _, item := range filters.Items {
		if item.Id == loose.Rules[0].Filter1Id {
			rate = item
		}
	}
	require.NotNil(t, rate)
	require.EqualValues(t, 200, rate.Params.TotalThreshold)
	require.EqualValues(t, 1, rate.UsedByRules)

	rate.Params.TotalThreshold = 500
	_, err = repo.UpdateFilter(f.ctx, 0, &pb.UpdateCcFilterRequest{Id: rate.Id, Data: rate})
	require.NoError(t, err)
	require.NoError(t, repo.EnsureBuiltin(f.ctx))
	again, err := repo.ListFilters(f.ctx, 0, &pb.ListCcFiltersRequest{})
	require.NoError(t, err)
	for _, item := range again.Items {
		if item.Id == rate.Id {
			require.EqualValues(t, 500, item.Params.TotalThreshold, "restart must not reset thresholds")
		}
	}
}

// R-CC-05: a built-in group is never deleted, even once disabled.
func TestRCC05PostgresBuiltinGroupCannotBeDeleted(t *testing.T) {
	f, repo := ccTestRepo(t)
	require.NoError(t, repo.EnsureBuiltin(f.ctx))
	row, err := repo.nodes().client.CcRuleGroup.Query().Where(ccrulegroup.BuiltinCodeEQ("JS")).Only(f.ctx)
	require.NoError(t, err)
	require.Equal(t, "CC_BUILTIN_PROTECTED", s2Reason(t, repo.DeleteRuleGroup(f.ctx, 0, row.ID)))
}

// Ownership: customers own their objects, may use enabled system ones, and never
// see or change another customer's or change a system one.
func TestM701PostgresOwnership(t *testing.T) {
	f, repo := ccTestRepo(t)
	system, err := repo.CreateMatcher(f.ctx, 0, ccMatcherInput("system-api"))
	require.NoError(t, err)
	require.True(t, system.System)
	mine, err := repo.CreateMatcher(f.ctx, m506Customer, ccMatcherInput("mine"))
	require.NoError(t, err)
	require.False(t, mine.System)
	require.Equal(t, uint64(m506Customer), mine.GetUserId())
	other, err := repo.CreateMatcher(f.ctx, m506Other, ccMatcherInput("other"))
	require.NoError(t, err)

	list, err := repo.ListMatchers(f.ctx, m506Customer, &pb.ListCcMatchersRequest{})
	require.NoError(t, err)
	names := []string{}
	for _, item := range list.Items {
		names = append(names, item.Name)
	}
	require.ElementsMatch(t, []string{"system-api", "mine"}, names)

	adminList, err := repo.ListMatchers(f.ctx, 0, &pb.ListCcMatchersRequest{})
	require.NoError(t, err)
	require.Len(t, adminList.Items, 1, "the admin portal lists system objects")
	user := uint64(m506Customer)
	adminUser, err := repo.ListMatchers(f.ctx, 0, &pb.ListCcMatchersRequest{UserId: &user})
	require.NoError(t, err)
	require.Len(t, adminUser.Items, 1)
	require.Equal(t, "mine", adminUser.Items[0].Name)

	update := func(scope uint32, id uint64) error {
		_, err := repo.UpdateMatcher(f.ctx, scope, &pb.UpdateCcMatcherRequest{Id: id, Data: ccMatcherInput("renamed")})
		return err
	}
	require.Equal(t, "CC_SYSTEM_READONLY", s2Reason(t, update(m506Customer, system.Id)))
	require.Equal(t, "CC_NOT_FOUND", s2Reason(t, update(m506Customer, other.Id)))
	require.Equal(t, "CC_NOT_FOUND", s2Reason(t, update(0, mine.Id)), "admins manage system objects only")
	require.NoError(t, update(m506Customer, mine.Id))

	// A disabled system matcher is hidden from customers.
	off := ccMatcherInput("system-api")
	off.Enabled = false
	_, err = repo.UpdateMatcher(f.ctx, 0, &pb.UpdateCcMatcherRequest{Id: system.Id, Data: off})
	require.NoError(t, err)
	list, err = repo.ListMatchers(f.ctx, m506Customer, &pb.ListCcMatchersRequest{})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)

	// A system object cannot be created in a customer's name or the reverse.
	asOther := ccMatcherInput("x")
	asOther.UserId = &user
	_, err = repo.CreateMatcher(f.ctx, 0, asOther)
	require.Equal(t, "CC_INVALID_REQUEST", s2Reason(t, err))
	otherUser := uint64(m506Other)
	asOther.UserId = &otherUser
	_, err = repo.CreateMatcher(f.ctx, m506Customer, asOther)
	require.Equal(t, "CC_INVALID_REQUEST", s2Reason(t, err))
}

// R-CC-01: rules keep their order, filter 2 is optional, and every reference
// must be enabled and usable by the group's owner.
func TestRCC01PostgresRuleGroupReferencesAndOrder(t *testing.T) {
	f, repo := ccTestRepo(t)
	m1, err := repo.CreateMatcher(f.ctx, m506Customer, ccMatcherInput("m1"))
	require.NoError(t, err)
	m2, err := repo.CreateMatcher(f.ctx, m506Customer, ccMatcherInput("m2"))
	require.NoError(t, err)
	f1, err := repo.CreateFilter(f.ctx, m506Customer, ccFilterInput("f1"))
	require.NoError(t, err)
	f2, err := repo.CreateFilter(f.ctx, m506Customer, ccFilterInput("f2"))
	require.NoError(t, err)
	sysFilter, err := repo.CreateFilter(f.ctx, 0, ccFilterInput("sys-slide"))
	require.NoError(t, err)
	otherMatcher, err := repo.CreateMatcher(f.ctx, m506Other, ccMatcherInput("theirs"))
	require.NoError(t, err)
	disabled := ccMatcherInput("off")
	disabled.Enabled = false
	off, err := repo.CreateMatcher(f.ctx, m506Customer, disabled)
	require.NoError(t, err)

	group, err := repo.CreateRuleGroup(f.ctx, m506Customer, &pb.CcRuleGroup{Name: "g", Enabled: true, Rules: []*pb.CcRule{
		ccRule(m2.Id, f2.Id, 0), ccRule(m1.Id, f1.Id, sysFilter.Id),
	}})
	require.NoError(t, err)
	require.Equal(t, uint64(1), group.Revision)
	require.Equal(t, []uint64{m2.Id, m1.Id}, []uint64{group.Rules[0].MatcherId, group.Rules[1].MatcherId}, "order is kept as sent")
	require.Equal(t, sysFilter.Id, group.Rules[1].Filter2Id, "customers may use enabled system filters")

	bad := map[string][]*pb.CcRule{
		"another customer's matcher": {ccRule(otherMatcher.Id, f1.Id, 0)},
		"disabled matcher":           {ccRule(off.Id, f1.Id, 0)},
		"missing filter":             {ccRule(m1.Id, 999999, 0)},
	}
	for name, rules := range bad {
		_, err = repo.CreateRuleGroup(f.ctx, m506Customer, &pb.CcRuleGroup{Name: "bad-" + name, Enabled: true, Rules: rules})
		require.Equal(t, "CC_RULE_REFERENCE", s2Reason(t, err), name)
	}
	_, err = repo.CreateRuleGroup(f.ctx, m506Customer, &pb.CcRuleGroup{Name: "empty", Enabled: true})
	require.Equal(t, "CC_INVALID_RULE_COUNT", s2Reason(t, err))
	_, err = repo.CreateRuleGroup(f.ctx, m506Customer, &pb.CcRuleGroup{Name: "g", Enabled: true, Rules: []*pb.CcRule{ccRule(m1.Id, f1.Id, 0)}})
	require.Equal(t, "CC_NAME_TAKEN", s2Reason(t, err))

	// A system group may use system objects only.
	_, err = repo.CreateRuleGroup(f.ctx, 0, &pb.CcRuleGroup{Name: "sys", Enabled: true, Visible: true, Rules: []*pb.CcRule{ccRule(m1.Id, sysFilter.Id, 0)}})
	require.Equal(t, "CC_RULE_REFERENCE", s2Reason(t, err))

	// Update replaces the rules and needs the current revision.
	group.Rules = []*pb.CcRule{ccRule(m1.Id, f1.Id, 0)}
	updated, err := repo.UpdateRuleGroup(f.ctx, m506Customer, &pb.UpdateCcRuleGroupRequest{Id: group.Id, Data: group})
	require.NoError(t, err)
	require.Equal(t, uint64(2), updated.Revision)
	require.Len(t, updated.Rules, 1)
	_, err = repo.UpdateRuleGroup(f.ctx, m506Customer, &pb.UpdateCcRuleGroupRequest{Id: group.Id, Data: group})
	require.Equal(t, "CC_CONFLICT_REVISION", s2Reason(t, err))
	_, err = repo.UpdateRuleGroup(f.ctx, m506Other, &pb.UpdateCcRuleGroupRequest{Id: group.Id, Data: updated})
	require.Equal(t, "CC_NOT_FOUND", s2Reason(t, err))
}

// R-CC-05: a matcher, filter or group is deleted only after it is disabled, and
// a matcher or filter a rule uses stays until the rule is gone.
func TestRCC05PostgresDeleteNeedsDisabledAndUnused(t *testing.T) {
	f, repo := ccTestRepo(t)
	m, err := repo.CreateMatcher(f.ctx, m506Customer, ccMatcherInput("m"))
	require.NoError(t, err)
	flt, err := repo.CreateFilter(f.ctx, m506Customer, ccFilterInput("f"))
	require.NoError(t, err)
	group, err := repo.CreateRuleGroup(f.ctx, m506Customer, &pb.CcRuleGroup{Name: "g", Enabled: true, Rules: []*pb.CcRule{ccRule(m.Id, flt.Id, 0)}})
	require.NoError(t, err)

	require.Equal(t, "CC_MUST_DISABLE_FIRST", s2Reason(t, repo.DeleteMatcher(f.ctx, m506Customer, m.Id)))
	m.Enabled = false
	_, err = repo.UpdateMatcher(f.ctx, m506Customer, &pb.UpdateCcMatcherRequest{Id: m.Id, Data: m})
	require.NoError(t, err)
	require.Equal(t, "CC_IN_USE", s2Reason(t, repo.DeleteMatcher(f.ctx, m506Customer, m.Id)))
	flt.Enabled = false
	_, err = repo.UpdateFilter(f.ctx, m506Customer, &pb.UpdateCcFilterRequest{Id: flt.Id, Data: flt})
	require.NoError(t, err)
	require.Equal(t, "CC_IN_USE", s2Reason(t, repo.DeleteFilter(f.ctx, m506Customer, flt.Id)))

	// Another customer cannot delete it; the owner deletes the group first.
	require.Equal(t, "CC_NOT_FOUND", s2Reason(t, repo.DeleteRuleGroup(f.ctx, m506Other, group.Id)))
	require.Equal(t, "CC_MUST_DISABLE_FIRST", s2Reason(t, repo.DeleteRuleGroup(f.ctx, m506Customer, group.Id)))
	group.Enabled = false
	_, err = repo.UpdateRuleGroup(f.ctx, m506Customer, &pb.UpdateCcRuleGroupRequest{Id: group.Id, Data: group})
	require.NoError(t, err, "a group can be retired while its matcher and filter are disabled")
	require.NoError(t, repo.DeleteRuleGroup(f.ctx, m506Customer, group.Id))
	require.NoError(t, repo.DeleteMatcher(f.ctx, m506Customer, m.Id))
	require.NoError(t, repo.DeleteFilter(f.ctx, m506Customer, flt.Id))
}

// §14: the per-user cap is the larger of the minimum and multiplier × sites, and
// the rule cap counts rules across the user's groups.
func TestM701PostgresPerUserCaps(t *testing.T) {
	f, repo := ccTestRepo(t)
	for i := 0; i < biz.DefaultRelatedMinimum; i++ {
		_, err := repo.CreateMatcher(f.ctx, m506Customer, ccMatcherInput("m"+string(rune('a'+i))))
		require.NoError(t, err)
	}
	_, err := repo.CreateMatcher(f.ctx, m506Customer, ccMatcherInput("one-too-many"))
	require.Equal(t, "CC_QUOTA_EXCEEDED", s2Reason(t, err))
	_, err = repo.CreateMatcher(f.ctx, m506Other, ccMatcherInput("m-other"))
	require.NoError(t, err, "the cap is per user")

	flt, err := repo.CreateFilter(f.ctx, m506Customer, ccFilterInput("f"))
	require.NoError(t, err)
	list, err := repo.ListMatchers(f.ctx, m506Customer, &pb.ListCcMatchersRequest{})
	require.NoError(t, err)
	matcherID := list.Items[0].Id
	rules := []*pb.CcRule{}
	for i := 0; i <= biz.DefaultRelatedMinimum; i++ {
		rules = append(rules, ccRule(matcherID, flt.Id, 0))
	}
	_, err = repo.CreateRuleGroup(f.ctx, m506Customer, &pb.CcRuleGroup{Name: "big", Enabled: true, Rules: rules})
	require.Equal(t, "CC_QUOTA_EXCEEDED", s2Reason(t, err))
	_, err = repo.CreateRuleGroup(f.ctx, m506Customer, &pb.CcRuleGroup{Name: "ok", Enabled: true, Rules: rules[:biz.DefaultRelatedMinimum]})
	require.NoError(t, err)
}

// A filter's type is fixed once created; its parameters stay validated.
func TestM701PostgresFilterTypeFixed(t *testing.T) {
	f, repo := ccTestRepo(t)
	flt, err := repo.CreateFilter(f.ctx, m506Customer, ccFilterInput("f"))
	require.NoError(t, err)
	flt.Type = "JS"
	_, err = repo.UpdateFilter(f.ctx, m506Customer, &pb.UpdateCcFilterRequest{Id: flt.Id, Data: flt})
	require.Equal(t, "CC_FILTER_TYPE_FIXED", s2Reason(t, err))
	flt.Type = "SLIDE"
	flt.Params.WindowSeconds = 0
	_, err = repo.UpdateFilter(f.ctx, m506Customer, &pb.UpdateCcFilterRequest{Id: flt.Id, Data: flt})
	require.Equal(t, "CC_INVALID_FILTER", s2Reason(t, err))
}

func urlAuthInput(name, secret string) *pb.CcFilter {
	return &pb.CcFilter{Name: name, Type: "URL_AUTH", Enabled: true, Secret: secret, Params: &pb.CcFilterParams{
		WindowSeconds: 60, AllowedFailures: 3, Mode: "A", MaxSkewSeconds: 300}}
}

// M7-03 §9.12: the URL authentication secret is required, sealed at rest bound to its row, kept when
// an edit leaves it empty, replaced when a new one is given, and never returned.
func TestM703PostgresURLAuthSecret(t *testing.T) {
	f, repo := ccTestRepo(t)
	_, err := repo.CreateFilter(f.ctx, m506Customer, urlAuthInput("no-secret", ""))
	require.Equal(t, "CC_SECRET_REQUIRED", s2Reason(t, err))
	_, err = repo.CreateFilter(f.ctx, m506Customer, urlAuthInput("short", "abc"))
	require.Equal(t, "CC_SECRET_INVALID", s2Reason(t, err))
	_, err = repo.CreateFilter(f.ctx, m506Customer, urlAuthInput("space", "has a space"))
	require.Equal(t, "CC_SECRET_INVALID", s2Reason(t, err))

	slide := ccFilterInput("slide-with-secret")
	slide.Secret = "test-only-secret"
	_, err = repo.CreateFilter(f.ctx, m506Customer, slide)
	require.Equal(t, "CC_SECRET_NOT_ALLOWED", s2Reason(t, err))

	created, err := repo.CreateFilter(f.ctx, m506Customer, urlAuthInput("signed", "test-only-secret"))
	require.NoError(t, err)
	require.True(t, created.HasSecret)
	require.Empty(t, created.Secret, "the secret is never returned")

	client := repo.nodes().client
	sealed := func() string {
		row, e := client.CcFilter.Get(f.ctx, created.Id)
		require.NoError(t, e)
		require.NotNil(t, row.SecretCiphertext)
		return *row.SecretCiphertext
	}
	first := sealed()
	require.NotContains(t, first, "test-only-secret")
	plain, err := repo.keys.Open(biz.CCFilterSecretAAD(created.Id), first)
	require.NoError(t, err)
	require.Equal(t, "test-only-secret", string(plain))
	_, err = repo.keys.Open(biz.CCFilterSecretAAD(created.Id+1), first)
	require.Error(t, err, "a ciphertext moved to another row must not open")

	// Editing without a secret keeps the stored one; the params never contain it.
	edit := created
	edit.Remark = "edited"
	updated, err := repo.UpdateFilter(f.ctx, m506Customer, &pb.UpdateCcFilterRequest{Id: created.Id, Data: edit})
	require.NoError(t, err)
	require.True(t, updated.HasSecret)
	require.Equal(t, first, sealed())
	listed, err := repo.ListFilters(f.ctx, m506Customer, &pb.ListCcFiltersRequest{})
	require.NoError(t, err)
	for _, item := range listed.Items {
		require.Empty(t, item.Secret)
	}

	edit.Secret = "another-secret-value"
	_, err = repo.UpdateFilter(f.ctx, m506Customer, &pb.UpdateCcFilterRequest{Id: created.Id, Data: edit})
	require.NoError(t, err)
	require.NotEqual(t, first, sealed())
	plain, err = repo.keys.Open(biz.CCFilterSecretAAD(created.Id), sealed())
	require.NoError(t, err)
	require.Equal(t, "another-secret-value", string(plain))

	// Key rotation covers the column.
	covered := false
	for _, scope := range masterSecretScopes {
		covered = covered || (scope.table == "cdn_cc_filter" && scope.column == "secret_ciphertext")
	}
	require.True(t, covered, "cdn_cc_filter.secret_ciphertext must be in the key rotation inventory")
}
