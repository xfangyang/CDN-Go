//go:build integration

package data

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/esx"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// M5-09 / §6.4 and U-082: real sold owner is required before ES is accessed;
// heartbeat evidence preserves explicit zeros and remains bound to its config.
func TestM509PostgresPackageUsageQueryBoundary(t *testing.T) {
	f := newM502(t)
	const owner = uint32(2101)
	pkg := f.open(t, owner, time.Hour)
	ctx := f.dns.ctx
	now := f.dns.now.UTC().Truncate(time.Minute).Add(10 * time.Second)
	minute := now.Truncate(time.Minute).Add(-time.Minute)

	t.Run("history scope and failures", func(t *testing.T) {
		cfg := NewNodeConfigRepo(f.dns.repo.Nodes, f.dns.repo.System, nil)
		request := &pb.GetPackageUsageHistoryRequest{
			Id: pkg.ID, StartAt: timestamppb.New(minute), EndAt: timestamppb.New(minute.Add(time.Minute)),
		}
		unconfigured := NewPackageUsageQueryRepo(cfg, nil)
		_, err := unconfigured.UserHistory(ctx, request, owner)
		require.ErrorContains(t, err, "ES_UNCONFIGURED")
		var calls int
		var fault error
		var rows []json.RawMessage
		reader := m509UsageReader(func(_ context.Context, uid, id uint64, start, end time.Time, after *esx.PackageUsageCursor) (esx.PackageUsagePage, error) {
			calls++
			require.Equal(t, pkg.UserID, uid)
			require.Equal(t, pkg.ID, id)
			require.Equal(t, minute, start)
			require.Equal(t, minute.Add(time.Minute), end)
			require.Nil(t, after)
			return esx.PackageUsagePage{Documents: rows}, fault
		})
		repo := NewPackageUsageQueryRepo(cfg, reader)
		_, err = repo.UserHistory(ctx, request, owner+1)
		require.ErrorContains(t, err, "USER_PACKAGE_NOT_FOUND")
		_, err = repo.UserHistory(ctx, request, 0)
		require.ErrorContains(t, err, "USER_PACKAGE_NOT_FOUND")
		require.Zero(t, calls)
		history, err := repo.UserHistory(ctx, request, owner)
		require.NoError(t, err)
		require.Empty(t, history.Points)
		require.Nil(t, history.NextBefore)

		rows = []json.RawMessage{m509HistoryDoc(t, minute, 509, strconv.FormatUint(pkg.UserID, 10), strconv.FormatUint(pkg.ID, 10), 600, 300)}
		history, err = repo.AdminHistory(ctx, request)
		require.NoError(t, err)
		require.Len(t, history.Points, 1)
		require.EqualValues(t, 600, history.Points[0].BytesOut)
		require.EqualValues(t, 300, history.Points[0].BodyBytesOut)

		fault = fmt.Errorf("TEST_ONLY_ES_DOWN")
		history, err = repo.UserHistory(ctx, request, owner)
		require.ErrorContains(t, err, "ES_UNAVAILABLE")
		require.Nil(t, history)
	})

	t.Run("transactional sample presence", func(t *testing.T) {
		nodeID := f.nodes[0].ID
		allowed := map[uint64]bool{pkg.ID: true}
		write := func(row *ent.NodePackageActivity) {
			t.Helper()
			require.NoError(t, f.dns.repo.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
				previous, err := readPackageActivity(ctx, tx.Client(), row.ID)
				if err != nil {
					return err
				}
				return persistPackageActivityTx(ctx, tx, now, row, previous, allowed)
			}))
		}
		initial := &ent.NodePackageActivity{ID: nodeID, ConfigVersion: 1, ConfigSha256: strings.Repeat("a", 64), SampledAt: &now,
			Connections:    map[uint64]uint64{pkg.ID: 0, pkg.ID + 1: 9},
			TrafficMinutes: map[uint64]map[int64]uint64{pkg.ID: {minute.Unix(): 0}},
		}
		write(initial)
		row := f.c.NodePackageActivity.GetX(ctx, nodeID)
		require.Equal(t, map[uint64]uint64{pkg.ID: 0}, row.Connections)
		require.Equal(t, map[int64]uint64{minute.Unix(): 0}, row.TrafficMinutes[pkg.ID])
		require.True(t, now.Equal(*row.SampledAt))

		next := &ent.NodePackageActivity{ID: nodeID, ConfigVersion: 2, ConfigSha256: strings.Repeat("b", 64),
			Connections: map[uint64]uint64{}, TrafficMinutes: map[uint64]map[int64]uint64{pkg.ID: {minute.Unix(): 600}}}
		write(next)
		row = f.c.NodePackageActivity.GetX(ctx, nodeID)
		require.EqualValues(t, 2, row.ConfigVersion)
		require.Nil(t, row.SampledAt)
		require.Empty(t, row.Connections)
		require.Equal(t, map[int64]uint64{minute.Unix(): 600}, row.TrafficMinutes[pkg.ID])
	})
}
