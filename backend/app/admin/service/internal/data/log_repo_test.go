package data

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/esx"

	appViewer "cdn-go/pkg/entgo/viewer"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"

	"cdn-go/pkg/configvalue"
)

type fakeLogStore struct {
	queries []esx.LogQuery
	lines   []esx.Line
	err     error
}

func (f *fakeLogStore) Logs(_ context.Context, q esx.LogQuery, _, _ int) ([]esx.Line, uint64, error) {
	f.queries = append(f.queries, q)
	return f.lines, uint64(len(f.lines)), f.err
}

func (f *fakeLogStore) EachLog(_ context.Context, q esx.LogQuery, limit int, use func(esx.Line) error) (bool, error) {
	f.queries = append(f.queries, q)
	if f.err != nil {
		return false, f.err
	}
	for i, line := range f.lines {
		if i == limit {
			return true, nil
		}
		if err := use(line); err != nil {
			return false, err
		}
	}
	return false, nil
}

func (f *fakeLogStore) WAFSummary(_ context.Context, q esx.LogQuery, _ time.Duration) (esx.WAFSummary, error) {
	f.queries = append(f.queries, q)
	return esx.WAFSummary{Total: 2, Blocked: 2}, f.err
}

func logViewer(t *testing.T, id uint32, admin bool) biz.OverviewViewer {
	t.Helper()
	access := biz.PortalAccess{Account: &pb.MasterAccount{Id: id, UserType: "CUSTOMER"}, Codes: []string{"cdn:my-access-log:view", "cdn:my-access-log:download"}}
	if admin {
		access = biz.PortalAccess{Account: &pb.MasterAccount{Id: id, UserType: "ADMIN"}, Codes: []string{"cdn:access-log:view", "cdn:access-log:download"}}
	}
	v, err := biz.LogUsecase{}.Viewer(access, admin, true)
	require.NoError(t, err)
	return v
}

func reason(err error) string {
	if e := kerrors.FromError(err); e != nil {
		return e.Reason
	}
	return ""
}

// M8-04 / R-ES-01, R-STAT-08: a customer reads and downloads only its own lines, within the daily
// limit, and the file is gone once its retention passes.
func TestLogDownloads(t *testing.T) {
	ctx := appViewer.NewSystemViewerContext(context.Background())
	client := banTestClient(t)
	customers := m202Repository(t, client, "sqlite")
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	customers.Now = func() time.Time { return now }
	alice := uint32(m204CreateCustomer(t, customers, "log-alice", false).UserId)
	bob := uint32(m204CreateCustomer(t, customers, "log-bob", false).UserId)
	require.NoError(t, client.ResourceLimit.Create().SetScope("GLOBAL").SetScopeID(0).
		SetValuesJSON(map[string]json.RawMessage{"site": configvalue.Raw(map[string]any{"daily_log_downloads": 2, "log_retention_hours": 5})}).SetUpdatedBy(1).Exec(ctx))

	store := &fakeLogStore{lines: []esx.Line{{"@timestamp": "2026-12-22T17:00:00+08:00", "client_ip": "203.0.113.9", "uri": "=1+1", "user_id": "99", "node_id": "7", "status": float64(200)}}}
	repo := NewLogRepo(customers, t.TempDir()+"/downloads")
	repo.Store = store

	// The list: the account filter is forced, a node condition is ignored and hidden. / §9.1
	list, err := repo.List(ctx, logViewer(t, alice, false), &pb.ListLogsRequest{Kind: "ACCESS", UserId: uint64(bob), NodeId: 7})
	require.NoError(t, err)
	require.Equal(t, uint64(alice), store.queries[0].UserID)
	require.False(t, store.queries[0].AllUsers)
	require.Zero(t, store.queries[0].NodeID)
	require.Zero(t, list.Items[0].NodeId)
	require.Zero(t, list.Items[0].UserId)
	require.Equal(t, uint32(200), list.Items[0].Status)

	create := func(user uint32) (*pb.LogDownload, error) {
		return repo.CreateDownload(ctx, logViewer(t, user, false), &pb.CreateLogDownloadRequest{Kind: "ACCESS", Range: "H24", UserId: uint64(bob), Host: "a.example.test"})
	}
	first, err := create(alice)
	require.NoError(t, err)
	require.Equal(t, "PENDING", first.Status)
	require.Equal(t, now.Add(5*time.Hour), first.ExpiresAt.AsTime())
	require.Equal(t, map[string]string{"host": "a.example.test"}, first.Conditions)
	_, err = create(alice)
	require.NoError(t, err)
	_, err = create(alice)
	require.Equal(t, "LOG_DOWNLOAD_QUOTA_EXCEEDED", reason(err), "R-STAT-08: the third request of the day")
	_, err = create(bob)
	require.NoError(t, err, "the limit counts each user by itself")

	_, err = repo.ReadDownload(ctx, logViewer(t, alice, false), &pb.ReadLogDownloadRequest{Id: first.Id})
	require.Equal(t, "LOG_DOWNLOAD_NOT_READY", reason(err))
	require.NoError(t, repo.Work(ctx))
	for _, q := range store.queries[1:] {
		require.False(t, q.AllUsers, "a customer's file never reads the whole platform")
		require.NotZero(t, q.UserID)
	}
	mine, err := repo.ListDownloads(ctx, logViewer(t, alice, false), &pb.ListLogDownloadsRequest{})
	require.NoError(t, err)
	require.Equal(t, uint64(2), mine.Total)
	require.Equal(t, [2]uint64{2, 2}, [2]uint64{mine.DailyLimit, mine.UsedToday})
	require.Equal(t, "DONE", mine.Items[1].Status)
	require.Equal(t, uint64(1), mine.Items[1].Lines)
	require.Zero(t, mine.Items[1].UserId)

	piece, err := repo.ReadDownload(ctx, logViewer(t, alice, false), &pb.ReadLogDownloadRequest{Id: first.Id})
	require.NoError(t, err)
	require.Equal(t, piece.Size, uint64(len(piece.Content)))
	unzipped, err := gzip.NewReader(strings.NewReader(string(piece.Content)))
	require.NoError(t, err)
	text, err := io.ReadAll(unzipped)
	require.NoError(t, err)
	require.Contains(t, string(text), "203.0.113.9")
	require.Contains(t, string(text), "'=1+1", "a visitor's text is never a formula")
	require.NotContains(t, string(text), "节点 ID")

	// R-STAT-08: only the owner and administrators.
	_, err = repo.ReadDownload(ctx, logViewer(t, bob, false), &pb.ReadLogDownloadRequest{Id: first.Id})
	require.Equal(t, "LOG_DOWNLOAD_NOT_FOUND", reason(err))
	_, err = repo.ReadDownload(ctx, logViewer(t, 1, true), &pb.ReadLogDownloadRequest{Id: first.Id})
	require.NoError(t, err)
	all, err := repo.ListDownloads(ctx, logViewer(t, 1, true), &pb.ListLogDownloadsRequest{})
	require.NoError(t, err)
	require.Equal(t, uint64(3), all.Total)

	// R-STAT-08: the file is removed when its time is up.
	now = now.Add(5 * time.Hour)
	_, err = repo.ReadDownload(ctx, logViewer(t, alice, false), &pb.ReadLogDownloadRequest{Id: first.Id})
	require.Equal(t, "LOG_DOWNLOAD_NOT_READY", reason(err))
	require.NoError(t, repo.Work(ctx))
	left, err := os.ReadDir(repo.Dir)
	require.NoError(t, err)
	require.Empty(t, left)
	require.Equal(t, "EXPIRED", client.LogDownload.GetX(ctx, first.Id).Status.String())
}

// M8-04: a file that cannot be built is retried and then given up, without leftovers.
func TestLogDownloadFailure(t *testing.T) {
	ctx := appViewer.NewSystemViewerContext(context.Background())
	client := banTestClient(t)
	customers := m202Repository(t, client, "sqlite")
	repo := NewLogRepo(customers, t.TempDir())
	repo.Store = &fakeLogStore{err: errors.New("store is down")}
	row, err := repo.CreateDownload(ctx, logViewer(t, 1, true), &pb.CreateLogDownloadRequest{Kind: "WAF"})
	require.NoError(t, err)
	require.NoError(t, repo.Work(ctx))
	got := client.LogDownload.GetX(ctx, row.Id)
	require.Equal(t, "FAILED", got.Status.String())
	require.Equal(t, uint32(biz.LogDownloadAttempts), got.Attempts)
	require.Equal(t, "EXPORT_FAILED", got.ErrorCode)
	left, err := os.ReadDir(repo.Dir)
	require.NoError(t, err)
	require.Empty(t, left)

	// A download taken from a ranking row keeps that row's condition, so the file matches the page.
	ranked, err := repo.CreateDownload(ctx, logViewer(t, 1, true), &pb.CreateLogDownloadRequest{Kind: "ACCESS", Dimension: "IP", Value: "203.0.113.*"})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"dimension": "IP", "value": "203.0.113.*"}, ranked.Conditions)

	_, err = repo.CreateDownload(ctx, logViewer(t, 1, true), &pb.CreateLogDownloadRequest{Kind: "ACCESS", ClientIp: "nonsense"})
	require.Equal(t, "LOG_INVALID_ARGUMENT", reason(err))
}
