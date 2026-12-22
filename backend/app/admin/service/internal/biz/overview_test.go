package biz

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
)

func TestOverviewWindows(t *testing.T) {
	zone, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	now := time.Date(2026, 12, 22, 16, 30, 45, 0, zone)
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, zone) }
	check := func(name string, from, to, previousFrom, previousTo time.Time, step time.Duration) {
		t.Helper()
		w, err := ResolveOverviewWindow(name, nil, nil, now, zone)
		require.NoError(t, err)
		require.True(t, w.From.Equal(from) && w.To.Equal(to), "%s: %v..%v", name, w.From, w.To)
		require.True(t, w.PreviousFrom.Equal(previousFrom) && w.PreviousTo.Equal(previousTo), "%s previous: %v..%v", name, w.PreviousFrom, w.PreviousTo)
		require.Equal(t, step, w.Step, name)
	}
	// R-OV-03: every quick range; today is compared with the same hours yesterday.
	check("M5", at(22, 16, 25), at(22, 16, 30), at(22, 16, 20), at(22, 16, 25), time.Minute)
	check("M30", at(22, 16, 0), at(22, 16, 30), at(22, 15, 30), at(22, 16, 0), time.Minute)
	check("H1", at(22, 15, 30), at(22, 16, 30), at(22, 14, 30), at(22, 15, 30), time.Minute)
	check("TODAY", at(22, 0, 0), at(22, 16, 30), at(21, 0, 0), at(21, 16, 30), 5*time.Minute)
	check("YESTERDAY", at(21, 0, 0), at(22, 0, 0), at(20, 0, 0), at(21, 0, 0), 5*time.Minute)
	check("D7", at(16, 0, 0), at(22, 16, 30), at(9, 0, 0), at(15, 16, 30), time.Hour)
	check("D30", time.Date(2026, 11, 23, 0, 0, 0, 0, zone), at(22, 16, 30), time.Date(2026, 10, 24, 0, 0, 0, 0, zone), time.Date(2026, 11, 22, 16, 30, 0, 0, zone), 24*time.Hour)

	// R-STAT-07: a custom range needs both ends, in order.
	from, to := at(20, 0, 0), at(21, 0, 0)
	w, err := ResolveOverviewWindow("CUSTOM", &from, &to, now, zone)
	require.NoError(t, err)
	require.Equal(t, 5*time.Minute, w.Step)
	require.True(t, w.PreviousFrom.Equal(at(19, 0, 0)))
	for _, bad := range []struct{ from, to *time.Time }{{nil, &to}, {&from, nil}, {&to, &from}} {
		_, err = ResolveOverviewWindow("CUSTOM", bad.from, bad.to, now, zone)
		require.Error(t, err)
	}
	_, err = ResolveOverviewWindow("FOREVER", nil, nil, now, zone)
	require.Error(t, err)

	// Operations ranges count whole days in the site's zone.
	_, _, dates, err := OverviewOperationsDates("D7", now, zone)
	require.NoError(t, err)
	require.Len(t, dates, 7)
	require.Equal(t, "2026-12-16", dates[0])
	require.Equal(t, "2026-12-22", dates[6])
	_, _, dates, err = OverviewOperationsDates("LAST_MONTH", now, zone)
	require.NoError(t, err)
	require.Len(t, dates, 30)
	require.Equal(t, "2026-11-01", dates[0])
}

func TestOverviewScopeAndRanking(t *testing.T) {
	// R-ES-01: an unset scope reads nothing, and a customer is pinned to its own id.
	_, _, err := StatScope{}.Filter()
	require.Error(t, err)
	_, err = UserScope(0)
	require.Error(t, err)
	usecase := OverviewUsecase{}
	customer := PortalAccess{Account: &pb.MasterAccount{Id: 7, UserType: "CUSTOMER"}, Codes: []string{"cdn:portal:view"}}
	viewer, err := usecase.UserViewer(customer)
	require.NoError(t, err)
	id, all, err := viewer.Scope.Filter()
	require.NoError(t, err)
	require.False(t, all)
	require.EqualValues(t, 7, id)
	_, err = usecase.AdminViewer(customer)
	require.Error(t, err)
	admin, err := usecase.AdminViewer(PortalAccess{Account: &pb.MasterAccount{Id: 1, UserType: "ADMIN"}, Codes: []string{"cdn:overview:view"}})
	require.NoError(t, err)
	require.False(t, admin.May("cdn:finance:view"))

	// R-STAT-04: requests, then traffic, then name.
	sorted := SortOverviewTop([]*pb.OverviewTopItem{
		{Key: "b", Requests: 2, Bytes: 10}, {Key: "a", Requests: 2, Bytes: 10}, {Key: "c", Requests: 2, Bytes: 99}, {Key: "d", Requests: 5}, {Key: "e", Requests: 1},
	}, 4)
	keys := []string{}
	for _, item := range sorted {
		keys = append(keys, item.Key)
	}
	require.Equal(t, []string{"d", "c", "a", "b"}, keys)

	// R-STAT-05 and R-STAT-09.
	require.Equal(t, "203.0.113.*", MaskRankedIP("203.0.113.9"))
	require.Equal(t, "2001:db8::1", MaskRankedIP("2001:db8::1"))
	require.EqualValues(t, 8, OverviewBandwidth(60))
}

// M8-06：后台任务失败提醒只看最近 24 小时。
func TestOverviewRecentFailureWindow(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC)
	if got, want := RecentFailureSince(now), time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("RecentFailureSince = %s, want %s", got, want)
	}
}
