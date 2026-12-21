//go:build integration

package data

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/wafseed"

	"github.com/stretchr/testify/require"
)

func wafTestRepo(t *testing.T) (*m506Fixture, *WafRepo) {
	t.Helper()
	f := newM506(t)
	return f, NewWafRepo(f.dns.repo.Nodes)
}

func wafTestRule(id, needle string) *pb.WafRule {
	return &pb.WafRule{Id: id, Name: "rule " + id, Enable: true, Action: "protect", ActionConfig: &pb.WafActionConfig{Status: 403},
		MatcherGroups: []*pb.WafGroup{{Matcher: []*pb.WafCondition{{Field: "uri", Op: "contains", Value: []string{needle}}}}}}
}

func wafSubscription(rules int) []byte {
	var b strings.Builder
	b.WriteString(`{"version":1,"generated_at":"2026-12-18T00:00:00Z","rules":[`)
	for i := 0; i < rules; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"id":"s` + string(rune('a'+i%26)) + string(rune('a'+i/26)) + `","name":"n","action":"protect","action_config":{"status":403},` +
			`"matcher_groups":[{"matcher":[{"field":"uri","op":"contains","value":"/x"}]}]}`)
	}
	b.WriteString(`]}`)
	return []byte(b.String())
}

// R-WAF-01: a customer owns manual libraries, whose rules keep the order they were saved in.
func TestRWAF01PostgresManualLibraryKeepsRuleOrder(t *testing.T) {
	f, repo := wafTestRepo(t)
	created, err := repo.Create(f.ctx, m506Customer, &pb.WafLibrary{Name: "mine", Rules: []*pb.WafRule{wafTestRule("", "/c"), wafTestRule("", "/a")}})
	require.NoError(t, err)
	require.Equal(t, []string{"m1", "m2"}, []string{created.Rules[0].Id, created.Rules[1].Id})
	require.Equal(t, "/c", created.Rules[0].MatcherGroups[0].Matcher[0].Value[0])
	require.False(t, created.System)

	created.Rules = created.Rules[:1]
	updated, err := repo.Update(f.ctx, m506Customer, &pb.UpdateWafLibraryRequest{Id: created.Id, Data: created})
	require.NoError(t, err)
	require.Len(t, updated.Rules, 1)
	require.EqualValues(t, created.Revision+1, updated.Revision)
	_, err = repo.Update(f.ctx, m506Customer, &pb.UpdateWafLibraryRequest{Id: created.Id, Data: created})
	require.Equal(t, "WAF_CONFLICT_REVISION", s2Reason(t, err), "a stale revision is refused")

	_, err = repo.Create(f.ctx, m506Customer, &pb.WafLibrary{Name: "mine"})
	require.Equal(t, "WAF_NAME_TAKEN", s2Reason(t, err))
	_, err = repo.Create(f.ctx, m506Other, &pb.WafLibrary{Name: "mine"})
	require.NoError(t, err, "another customer may use the same name")
}

// R-WAF-01: a customer neither sees nor changes another customer's library; global ones are visible, read-only.
func TestRWAF01PostgresOwnership(t *testing.T) {
	f, repo := wafTestRepo(t)
	mine, err := repo.Create(f.ctx, m506Customer, &pb.WafLibrary{Name: "mine"})
	require.NoError(t, err)
	global, err := repo.Create(f.ctx, 0, &pb.WafLibrary{Name: "global"})
	require.NoError(t, err)

	_, err = repo.Get(f.ctx, m506Other, mine.Id)
	require.Equal(t, "WAF_NOT_FOUND", s2Reason(t, err))
	_, err = repo.Update(f.ctx, m506Other, &pb.UpdateWafLibraryRequest{Id: mine.Id, Data: mine})
	require.Equal(t, "WAF_NOT_FOUND", s2Reason(t, err))
	require.Equal(t, "WAF_NOT_FOUND", s2Reason(t, repo.Delete(f.ctx, m506Other, mine.Id)))

	got, err := repo.Get(f.ctx, m506Customer, global.Id)
	require.NoError(t, err)
	require.True(t, got.System)
	_, err = repo.Update(f.ctx, m506Customer, &pb.UpdateWafLibraryRequest{Id: global.Id, Data: got})
	require.Equal(t, "WAF_SYSTEM_READONLY", s2Reason(t, err))
	require.Equal(t, "WAF_SYSTEM_READONLY", s2Reason(t, repo.Delete(f.ctx, m506Customer, global.Id)))

	require.NoError(t, repo.EnsureBuiltin(f.ctx), "the preset library is seeded at start-up")
	list, err := repo.List(f.ctx, m506Customer, &pb.ListWafLibrariesRequest{})
	require.NoError(t, err)
	var names []string
	for _, item := range list.Items {
		names = append(names, item.Name)
	}
	require.Contains(t, names, "mine")
	require.Contains(t, names, "global")
	require.Contains(t, names, wafseed.BuiltinName)
	list, err = repo.List(f.ctx, m506Other, &pb.ListWafLibrariesRequest{})
	require.NoError(t, err)
	for _, item := range list.Items {
		require.NotEqual(t, "mine", item.Name)
	}
}

// §9.14: a customer holds at most WAFMaxLibraries libraries and may not subscribe.
func TestRWAF03PostgresCustomerLimits(t *testing.T) {
	f, repo := wafTestRepo(t)
	_, err := repo.Create(f.ctx, m506Customer, &pb.WafLibrary{Name: "sub", SubscriptionUrl: "https://example.com/rules.json"})
	require.Equal(t, "WAF_USER_SUBSCRIPTION", s2Reason(t, err))
	for i := 0; i < biz.WAFMaxLibraries; i++ {
		_, err = repo.Create(f.ctx, m506Customer, &pb.WafLibrary{Name: "lib" + string(rune('a'+i))})
		require.NoError(t, err)
	}
	_, err = repo.Create(f.ctx, m506Customer, &pb.WafLibrary{Name: "one-more"})
	require.Equal(t, "WAF_QUOTA_EXCEEDED", s2Reason(t, err))
	tooMany := &pb.WafLibrary{Name: "big"}
	for i := 0; i < biz.WAFManualRuleLimit+1; i++ {
		tooMany.Rules = append(tooMany.Rules, wafTestRule("", "/x"))
	}
	_, err = repo.Create(f.ctx, m506Other, tooMany)
	require.Equal(t, "WAF_RULE_LIMIT", s2Reason(t, err))
}

// R-WAF-03: a subscribed library takes the rules the address serves; a bad document changes nothing but the error.
func TestRWAF03PostgresSubscriptionSync(t *testing.T) {
	f, repo := wafTestRepo(t)
	served := wafSubscription(3)
	var fetchErr error
	repo.Fetch = func(_ context.Context, _ string, max int64) ([]byte, error) {
		require.EqualValues(t, biz.WAFSubscriptionMaxBytes, max)
		return served, fetchErr
	}
	lib, err := repo.Create(f.ctx, 0, &pb.WafLibrary{Name: "feed", SubscriptionUrl: "https://example.com/rules.json", SubscriptionIntervalMinutes: 60})
	require.NoError(t, err)
	require.NoError(t, repo.SweepSubscriptions(f.ctx))
	got, err := repo.Get(f.ctx, 0, lib.Id)
	require.NoError(t, err)
	require.Len(t, got.Rules, 3)
	require.Equal(t, "SUBSCRIPTION", got.Rules[0].Source)
	require.NotNil(t, got.LastSyncedAt)
	require.Empty(t, got.LastSyncError)

	// Not due yet: a sweep fetches nothing.
	served = wafSubscription(1)
	require.NoError(t, repo.SweepSubscriptions(f.ctx))
	got, _ = repo.Get(f.ctx, 0, lib.Id)
	require.Len(t, got.Rules, 3)

	// A bad document: the old rules stay, the error is shown and a retry is scheduled within 30 minutes.
	f.dns.now = f.dns.now.Add(61 * time.Minute)
	served = []byte(`{"version":1,"rules":[{"id":"x"}]}`)
	require.NoError(t, repo.SweepSubscriptions(f.ctx))
	got, _ = repo.Get(f.ctx, 0, lib.Id)
	require.Len(t, got.Rules, 3)
	require.NotEmpty(t, got.LastSyncError)
	fetchErr = errors.New("network down")
	f.dns.now = f.dns.now.Add(31 * time.Minute)
	require.NoError(t, repo.SweepSubscriptions(f.ctx))
	got, _ = repo.Get(f.ctx, 0, lib.Id)
	require.Contains(t, got.LastSyncError, "network down")

	// A good document replaces the rules; the manual button works at once.
	fetchErr, served = nil, wafSubscription(2)
	synced, err := repo.SyncNow(f.ctx, 0, lib.Id)
	require.NoError(t, err)
	require.Len(t, synced.Rules, 2)
	require.Empty(t, synced.LastSyncError)

	// A subscribed library's rules cannot be edited by hand; cancelling the subscription clears them.
	_, err = repo.SyncNow(f.ctx, m506Customer, lib.Id)
	require.Equal(t, "WAF_SYSTEM_READONLY", s2Reason(t, err))
	synced.SubscriptionUrl = ""
	cleared, err := repo.Update(f.ctx, 0, &pb.UpdateWafLibraryRequest{Id: lib.Id, Data: synced})
	require.NoError(t, err)
	require.Empty(t, cleared.Rules)
	_, err = repo.SyncNow(f.ctx, 0, lib.Id)
	require.Equal(t, "WAF_NO_SUBSCRIPTION", s2Reason(t, err))
}

// §9.14: the preset library is created once, is read-only and follows the rules the release ships.
func TestRWAF03PostgresPresetLibrary(t *testing.T) {
	f, repo := wafTestRepo(t)
	require.NoError(t, repo.EnsureBuiltin(f.ctx))
	require.NoError(t, repo.EnsureBuiltin(f.ctx))
	list, err := repo.List(f.ctx, 0, &pb.ListWafLibrariesRequest{})
	require.NoError(t, err)
	var preset *pb.WafLibrary
	for _, item := range list.Items {
		if item.BuiltinCode == wafseed.BuiltinCode {
			require.Nil(t, preset, "one preset library only")
			preset = item
		}
	}
	require.NotNil(t, preset)
	require.Greater(t, preset.RuleCount, uint32(10))
	got, err := repo.Get(f.ctx, 0, preset.Id)
	require.NoError(t, err)
	_, err = repo.Update(f.ctx, 0, &pb.UpdateWafLibraryRequest{Id: preset.Id, Data: got})
	require.Equal(t, "WAF_BUILTIN_READONLY", s2Reason(t, err))
	require.Equal(t, "WAF_BUILTIN_READONLY", s2Reason(t, repo.Delete(f.ctx, 0, preset.Id)))

	// A rule changed behind the repo's back is put back at the next start.
	_, err = f.c.WafRule.Delete().Exec(f.ctx)
	require.NoError(t, err)
	require.NoError(t, repo.EnsureBuiltin(f.ctx))
	again, err := repo.Get(f.ctx, 0, preset.Id)
	require.NoError(t, err)
	require.Equal(t, preset.RuleCount, again.RuleCount)
	require.Greater(t, again.Revision, got.Revision)
}
