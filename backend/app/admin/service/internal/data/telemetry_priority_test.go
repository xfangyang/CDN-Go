package data

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/enttest"
)

// M7-05: a backlog of failing telemetry projections must not delay a configuration build queued after it.
func TestM705ConfigBuildIsClaimedBeforeOlderTelemetryBacklog(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	ctx := t.Context()
	now := time.Now().UTC()
	repo := NewSystemRepo(&CustomerRepo{client: c, driver: "sqlite3", Now: func() time.Time { return now }})
	add := func(kind, key string, opts biz.TaskOptions) uint64 {
		tx, err := c.Tx(ctx)
		require.NoError(t, err)
		row, err := tx.Outbox.Create().SetType(kind).SetEventKey(key).SetPayloadCiphertext("x").SetNextAttemptAt(now.Add(-time.Minute)).Save(ctx)
		require.NoError(t, err)
		require.NoError(t, RecordSystemTaskTx(ctx, tx, row, opts))
		require.NoError(t, tx.Commit())
		return row.ID
	}
	for i := range 3 {
		add(biz.TelemetryTask, "telemetry:"+string(rune('a'+i)), telemetryTaskOptions(1))
	}
	build := add(biz.ConfigBuildTask, "config-build:1:2", biz.TaskOptions{Name: "build", ResourceType: "node", ResourceID: "1"})
	job, err := repo.ClaimTask(ctx, now, nil)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, build, job.ID)
}
