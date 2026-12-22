package biz

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestStatisticsWindows(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 34, 56, 0, time.UTC)
	// R-STAT-07: quick ranges are computed from now; charts end at the last full minute.
	w, err := ResolveSeriesWindow("H6", nil, nil, now)
	require.NoError(t, err)
	require.Equal(t, StatWindow{From: now.Truncate(time.Minute).Add(-6 * time.Hour), To: now.Truncate(time.Minute), Step: time.Minute}, w)
	from, to := now.Add(-72*time.Hour), now
	w, err = ResolveSeriesWindow("CUSTOM", &from, &to, now)
	require.NoError(t, err)
	require.Equal(t, 30*time.Minute, w.Step)
	w, err = ResolveRankingWindow("", nil, nil, now)
	require.NoError(t, err)
	require.Equal(t, StatWindow{From: now.Add(-5 * time.Minute), To: now}, w)
	// A custom range needs both ends, in order and not too long.
	far := now.Add(-32 * 24 * time.Hour)
	for _, bad := range [][2]*time.Time{{nil, &to}, {&from, nil}, {&to, &from}, {&far, &to}, {&to, &to}} {
		_, err = ResolveSeriesWindow("CUSTOM", bad[0], bad[1], now)
		require.Error(t, err)
		_, err = ResolveRankingWindow("CUSTOM", bad[0], bad[1], now)
		require.Error(t, err)
	}
	_, err = ResolveSeriesWindow("M5", nil, nil, now)
	require.Error(t, err)
	_, _, err = StatisticsFilters("x", "a.example.test", 70000)
	require.Error(t, err)
}

// R-STAT-03: empty minutes are zeroes, counts are summed and bandwidth is the peak.
func TestStatisticsPointsAreFilledAndSummed(t *testing.T) {
	at := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	window := StatWindow{From: at, To: at.Add(3 * time.Minute), Step: time.Minute}
	points, total := FillTrafficPoints(window, []*pb.TrafficPoint{
		{Time: timestamppb.New(at), BandwidthBps: 80, Requests: 3, Bytes: 600, Hits: 1, OriginSeconds: 0.25, OriginRequests: 1},
		{Time: timestamppb.New(at.Add(2 * time.Minute)), BandwidthBps: 40, Requests: 1, Bytes: 300, Status_4Xx: 1},
	})
	require.Len(t, points, 3)
	require.Zero(t, points[1].Requests)
	require.Equal(t, uint64(80), total.BandwidthBps)
	require.Equal(t, uint64(4), total.Requests)
	require.Equal(t, uint64(900), total.Bytes)
	require.Equal(t, uint64(1), total.Status_4Xx)
	require.InDelta(t, 0.25, total.OriginSeconds, 1e-9)
	ports, sum := FillPortPoints(window, []*pb.PortPoint{{Time: timestamppb.New(at.Add(time.Minute)), Connections: 2, BytesOut: 10, BytesIn: 5, BandwidthBps: 9}})
	require.Len(t, ports, 3)
	require.Equal(t, []uint64{2, 10, 5, 9}, []uint64{sum.Connections, sum.BytesOut, sum.BytesIn, sum.BandwidthBps})
}

// R-STAT-04: most requests first, then most traffic, then the name.
func TestStatisticsRankingOrder(t *testing.T) {
	items := []*pb.SiteRankingItem{{Key: "b", Requests: 2, Bytes: 5}, {Key: "a", Requests: 2, Bytes: 5}, {Key: "c", Requests: 2, Bytes: 9}, {Key: "d", Requests: 3}}
	SortSiteRanking(items)
	require.Equal(t, []string{"d", "c", "a", "b"}, []string{items[0].Key, items[1].Key, items[2].Key, items[3].Key})
	ports := []*pb.PortRankingItem{{Port: 9100, Connections: 1, BytesOut: 3}, {Port: 9000, Connections: 1, BytesIn: 9}, {Port: 9200, Connections: 2}}
	SortPortRanking(ports)
	require.Equal(t, []uint32{9200, 9000, 9100}, []uint32{ports[0].Port, ports[1].Port, ports[2].Port})
}

// R-ES-01: a customer stays on its own account whatever user it asks for.
func TestStatisticsScope(t *testing.T) {
	usecase := StatisticsUsecase{}
	admin, err := usecase.AdminViewer(PortalAccess{Account: &pb.MasterAccount{Id: 1, UserType: "ADMIN"}, Codes: []string{"cdn:statistics:view"}})
	require.NoError(t, err)
	require.True(t, admin.Platform())
	user, all, err := admin.Narrow(7).Filter()
	require.NoError(t, err)
	require.Equal(t, uint64(7), user)
	require.False(t, all)
	customer, err := usecase.UserViewer(PortalAccess{Account: &pb.MasterAccount{Id: 2, UserType: "CUSTOMER"}, Codes: []string{"cdn:my-statistics:view"}})
	require.NoError(t, err)
	user, all, err = customer.Narrow(7).Filter()
	require.NoError(t, err)
	require.Equal(t, uint64(2), user)
	require.False(t, all)
	require.False(t, customer.Platform())
	_, err = usecase.AdminViewer(PortalAccess{Account: &pb.MasterAccount{Id: 2, UserType: "CUSTOMER"}, Codes: []string{"cdn:statistics:view"}})
	require.Error(t, err)
	_, err = usecase.UserViewer(PortalAccess{Account: &pb.MasterAccount{Id: 2, UserType: "CUSTOMER"}})
	require.Error(t, err)
}
