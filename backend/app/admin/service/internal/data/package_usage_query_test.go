package data

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/esx"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestM509PackageMonitorSharedMinuteAndMissing(t *testing.T) {
	now := time.Date(2026, time.November, 12, 3, 5, 0, 0, time.UTC)
	at := now.Add(-30 * time.Second)
	newest, shared, expired := now.Add(-time.Minute), now.Add(-3*time.Minute), now.Add(-4*time.Minute)
	const pkg = uint64(19)
	a := &ent.NodePackageActivity{
		SampledAt: &at, Connections: map[uint64]uint64{pkg: 0},
		TrafficMinutes: map[uint64]map[int64]uint64{pkg: {newest.Unix(): 600, shared.Unix(): 1}},
	}
	b := &ent.NodePackageActivity{
		SampledAt: &at, Connections: map[uint64]uint64{pkg: 3},
		TrafficMinutes: map[uint64]map[int64]uint64{pkg: {shared.Unix(): 0, expired.Unix(): 999}},
	}
	nodes := []packageMonitorNode{
		{node: &ent.Node{ID: 41, Name: "TEST_ONLY_A", MainIP: "192.0.2.41"}, activity: a},
		{node: &ent.Node{ID: 42, Name: "TEST_ONLY_B", MainIP: "192.0.2.42"}, activity: b},
	}
	read := func(now time.Time) *pb.AdminPackageMonitor {
		t.Helper()
		got, err := aggregatePackageMonitor(now, &pb.PackageMonitor{Id: pkg}, nodes)
		require.NoError(t, err)
		return got
	}

	got := read(now)
	require.EqualValues(t, 3, *got.Summary.Connections)
	require.Equal(t, shared, got.Summary.BandwidthMinute.AsTime())
	require.InDelta(t, 8.0/60, *got.Summary.BandwidthBps, 1e-12)
	require.EqualValues(t, 0, *got.Nodes[0].Connections)
	require.Equal(t, newest, got.Nodes[0].BandwidthMinute.AsTime())
	require.EqualValues(t, 80, *got.Nodes[0].BandwidthBps)
	require.EqualValues(t, 0, *got.Nodes[1].BandwidthBps)

	got = read(now.Add(time.Microsecond))
	require.Nil(t, got.Summary.Connections, "age greater than 30 seconds")
	require.Nil(t, got.Summary.BandwidthBps, "shared minute ended more than two minutes ago")
	require.Nil(t, got.Nodes[1].BandwidthBps)
	require.NotNil(t, got.Nodes[0].BandwidthBps)

	delete(b.Connections, pkg)
	got = read(now)
	require.Nil(t, got.Summary.Connections)
	require.NotNil(t, got.Summary.BandwidthBps)
	nodes[1].activity = nil
	got = read(now)
	require.Nil(t, got.Summary.Connections)
	require.Nil(t, got.Summary.BandwidthBps)
	require.Len(t, got.Nodes, 2, "an unsampled placement remains in the denominator")

	nodes = nil
	got = read(now)
	require.Nil(t, got.Summary.Connections)
	require.Nil(t, got.Summary.BandwidthBps)
}

func TestM509PackageActivityStrictZeroAndGeneration(t *testing.T) {
	now := time.Date(2026, time.November, 12, 3, 5, 0, 0, time.UTC)
	oldAt, validMinute := now.Add(-time.Second), now.Add(-time.Minute)
	const pkg = uint64(19)
	wire := &agentpb.PackageActivity{
		ConfigVersion: 3, ConfigSha256: strings.Repeat("a", 64), SampledAt: timestamppb.New(oldAt),
		Connections: []*agentpb.PackageConnectionSample{{UserPackageId: pkg, Connections: trans.Ptr(uint64(0))}},
		TrafficMinutes: []*agentpb.PackageTrafficMinute{
			{UserPackageId: pkg, Minute: timestamppb.New(validMinute), BytesOut: trans.Ptr(uint64(0))},
			{UserPackageId: pkg, Minute: timestamppb.New(now), BytesOut: trans.Ptr(uint64(300))},
			{UserPackageId: pkg, Minute: timestamppb.New(now.Add(-4 * time.Minute)), BytesOut: trans.Ptr(uint64(600))},
		},
	}
	previous, err := packageActivityEvidence(41, now, wire)
	require.NoError(t, err)
	require.Equal(t, map[uint64]uint64{pkg: 0}, previous.Connections)
	require.Equal(t, map[int64]uint64{validMinute.Unix(): 0}, previous.TrafficMinutes[pkg])

	wire.SampledAt = timestamppb.New(now)
	wire.Connections[0].Connections = trans.Ptr(uint64(2))
	wire.TrafficMinutes = nil
	fresh, err := packageActivityEvidence(41, now, wire)
	require.NoError(t, err)
	mergePackageActivityEvidence(now, fresh, previous)
	require.Equal(t, map[uint64]uint64{pkg: 2}, fresh.Connections)
	require.Equal(t, previous.TrafficMinutes, fresh.TrafficMinutes)

	wire.ConfigVersion++
	wire.ConfigSha256 = strings.Repeat("b", 64)
	changed, err := packageActivityEvidence(41, now, wire)
	require.NoError(t, err)
	mergePackageActivityEvidence(now, changed, previous)
	require.Empty(t, changed.TrafficMinutes)

	wire.Connections[0].Connections = nil
	_, err = packageActivityEvidence(41, now, wire)
	require.Error(t, err, "missing count differs from explicit zero")
	wire.Connections, wire.SampledAt = nil, nil
	wire.TrafficMinutes = []*agentpb.PackageTrafficMinute{{UserPackageId: pkg, Minute: timestamppb.New(validMinute)}}
	_, err = packageActivityEvidence(41, now, wire)
	require.Error(t, err, "missing bytes differs from explicit zero")

	wire.TrafficMinutes[0].BytesOut = trans.Ptr(uint64(0))
	trafficOnly, err := packageActivityEvidence(41, now, wire)
	require.NoError(t, err)
	require.Nil(t, trafficOnly.SampledAt)
	require.Equal(t, map[int64]uint64{validMinute.Unix(): 0}, trafficOnly.TrafficMinutes[pkg])
}

type m509UsageReader func(context.Context, uint64, uint64, time.Time, time.Time, *esx.PackageUsageCursor) (esx.PackageUsagePage, error)

func (read m509UsageReader) LatestPackageUsagePage(ctx context.Context, owner, packageID uint64, start, end time.Time, after *esx.PackageUsageCursor) (esx.PackageUsagePage, error) {
	return read(ctx, owner, packageID, start, end, after)
}

func m509HistoryDoc(t *testing.T, at time.Time, id int, owner, pkg string, bytes, body uint64) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(packageUsageHistoryDocument{ID: fmt.Sprintf("%064x", id), Revision: 2, At: at,
		UserID: owner, PackageID: pkg, BytesOut: &bytes, BodyBytes: &body})
	require.NoError(t, err)
	return raw
}

func TestM509PackageUsageHistoryOriginalMinuteCursor(t *testing.T) {
	end := time.Date(2026, time.November, 12, 3, 5, 0, 0, time.UTC)
	start := end.Add(-24 * time.Hour)
	oldest := end.Add(-100 * time.Minute)
	firstPage := make([]json.RawMessage, 0, 100)
	for i := 1; i <= 100; i++ {
		firstPage = append(firstPage, m509HistoryDoc(t, end.Add(-time.Duration(i)*time.Minute), 2*i, "17", "19", 600, 300))
	}
	cursor := &esx.PackageUsageCursor{MinuteMillis: oldest.UnixMilli(), DocumentID: fmt.Sprintf("%064x", 200)}
	secondPage := []json.RawMessage{
		m509HistoryDoc(t, oldest, 201, "17", "19", 600, 100),
		m509HistoryDoc(t, oldest.Add(-time.Hour), 202, "17", "19", 0, 0),
	}
	var calls int
	reader := m509UsageReader(func(_ context.Context, owner, pkg uint64, from, before time.Time, after *esx.PackageUsageCursor) (esx.PackageUsagePage, error) {
		calls++
		require.EqualValues(t, 17, owner)
		require.EqualValues(t, 19, pkg)
		require.Equal(t, start, from)
		if before.Equal(oldest) {
			require.Nil(t, after)
			return esx.PackageUsagePage{Documents: secondPage[1:]}, nil
		}
		require.Equal(t, end, before)
		if after == nil {
			return esx.PackageUsagePage{Documents: firstPage, After: cursor}, nil
		}
		require.Equal(t, cursor, after)
		return esx.PackageUsagePage{Documents: secondPage}, nil
	})
	req := &pb.GetPackageUsageHistoryRequest{Id: 19, StartAt: timestamppb.New(start), EndAt: timestamppb.New(end)}
	a, b, err := packageUsageHistoryWindow(req)
	require.NoError(t, err)
	result, err := readPackageUsageHistory(t.Context(), reader, 17, 19, a, b)
	require.NoError(t, err)
	require.Equal(t, 2, calls)
	require.Len(t, result.Points, 100)
	require.EqualValues(t, 60, result.BucketSeconds)
	require.Equal(t, oldest, result.NextBefore.AsTime())
	point := result.Points[99]
	require.Equal(t, oldest, point.StartAt.AsTime())
	require.EqualValues(t, 1200, point.BytesOut, "one minute spans ES pages")
	require.EqualValues(t, 400, point.BodyBytesOut)
	require.EqualValues(t, 160, point.BandwidthBps)

	req.Before = result.NextBefore
	a, b, err = packageUsageHistoryWindow(req)
	require.NoError(t, err)
	result, err = readPackageUsageHistory(t.Context(), reader, 17, 19, a, b)
	require.NoError(t, err)
	require.Len(t, result.Points, 1, "return only observed minutes")
	require.Zero(t, result.Points[0].BytesOut)
	require.Nil(t, result.NextBefore)
}

func TestM509PackageUsageHistoryRejectsOutOfScopeDocument(t *testing.T) {
	end := time.Date(2026, time.November, 12, 3, 5, 0, 0, time.UTC)
	at := end.Add(-time.Minute)
	reader := m509UsageReader(func(context.Context, uint64, uint64, time.Time, time.Time, *esx.PackageUsageCursor) (esx.PackageUsagePage, error) {
		return esx.PackageUsagePage{Documents: []json.RawMessage{m509HistoryDoc(t, at, 1, "18", "19", 600, 200)}}, nil
	})
	result, err := readPackageUsageHistory(t.Context(), reader, 17, 19, at, end)
	require.ErrorContains(t, err, "ES_UNAVAILABLE")
	require.Nil(t, result)
}
