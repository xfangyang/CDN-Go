package biz

import (
	"cdn-go/pkg/usageproto"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type usageMemory struct {
	calls int
	err   error
}

func (r *usageMemory) StoreUsage(context.Context, uint64, []usageproto.Row) error {
	r.calls++
	return r.err
}

// R-USE-01: acknowledgement follows the complete PG transaction, never intent alone.
func TestM306UsageAcknowledgementAfterCommit(t *testing.T) {
	now := time.Now().UTC()
	row := usageproto.Row{ResourceType: "site", ResourceID: "1", Minute: now.Truncate(time.Minute).Add(-time.Minute).Unix(), Requests: 1, BodyBytesOut: 10, BytesOut: 100}
	req := usageproto.Request([]usageproto.Row{row})
	repo := &usageMemory{err: errors.New("TEST_ONLY_PG_ROLLBACK")}
	u := &Usage{Repository: repo, Now: func() time.Time { return now }}
	response, e := u.Report(t.Context(), 1, req)
	require.Error(t, e)
	require.Nil(t, response)
	repo.err = nil
	response, e = u.Report(t.Context(), 1, req)
	require.NoError(t, e)
	digest, e := usageproto.Digest(req)
	require.NoError(t, e)
	require.Equal(t, digest, response.Sha256)
	response, e = u.Report(t.Context(), 1, nil)
	require.Error(t, e)
	require.Nil(t, response)
	require.Equal(t, 2, repo.calls)
	response, e = u.Report(t.Context(), 0, req)
	require.Error(t, e)
	require.Nil(t, response)
	require.Equal(t, 2, repo.calls)
	response, e = (*Usage)(nil).Report(t.Context(), 1, req)
	require.Error(t, e)
	require.Nil(t, response)
}
