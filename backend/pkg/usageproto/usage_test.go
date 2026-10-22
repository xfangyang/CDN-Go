package usageproto

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestM306_R_USE_01_U044(t *testing.T) {
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	minute := now.Add(-time.Minute).Unix()
	row := Row{ResourceType: "site", ResourceID: "9007199254740993", Minute: minute, Requests: 2, BodyBytesOut: 8, BytesOut: 100, Status2xx: 1, Status4xx: 1, Blocked: 1}
	require.NoError(t, row.Validate(now))
	back, e := FromProto(row.Proto())
	require.NoError(t, e)
	require.Equal(t, row, back)
	req := Request([]Row{row})
	digest, e := Digest(req)
	require.NoError(t, e)
	require.Len(t, digest, 64)
	deadline := ExpiresAt(minute)
	require.Equal(t, time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC), deadline)
	require.False(t, Expired(minute, deadline.Add(-time.Nanosecond)))
	require.True(t, Expired(minute, deadline))
	require.True(t, Expired(minute, deadline.Add(time.Second)))
	rows, e := Validate(req, now)
	require.NoError(t, e)
	require.Equal(t, []Row{row}, rows)
	for _, change := range []func(*Row){func(r *Row) { r.ResourceID = "01" }, func(r *Row) { r.ResourceType = "node" }, func(r *Row) { r.Minute++ }, func(r *Row) { r.Minute = now.Unix() }, func(r *Row) { r.BytesOut = MaxCounter + 1 }, func(r *Row) { r.BodyBytesOut = 101 }, func(r *Row) { r.Blocked = 3 }, func(r *Row) { r.ResourceType = "stream" }, func(r *Row) { r.Status5xx = 3 }} {
		bad := row
		change(&bad)
		require.Error(t, bad.Validate(now))
	}
	_, e = Validate(Request([]Row{row, row}), now)
	require.Error(t, e)
	_, e = Validate(nil, now)
	require.Error(t, e)
	_, e = FromProto(nil)
	require.Error(t, e)
	bad := row.Proto()
	bad.Minute.Nanos = 1
	_, e = FromProto(bad)
	require.Error(t, e)
	_, e = Validate(Request(make([]Row, MaxBatch+1)), now)
	require.Error(t, e)
	stream := Row{ResourceType: "stream", ResourceID: "1", Minute: minute, Requests: 1, BytesOut: 17, BodyBytesOut: 17}
	require.NoError(t, stream.Validate(now))
}
