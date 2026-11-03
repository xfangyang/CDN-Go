package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

// R-TASK-01/U-063: new task kinds retain their own failure/deadline receipts without changing older kinds.
func TestM405MonitorTaskFailureClassification(t *testing.T) {
	for _, tc := range []struct{ kind, failed, deadline string }{
		{biz.MonitorProjectionTask, "ES_PROJECTION_FAILED", "ES_PROJECTION_RETRY_DEADLINE"},
		{biz.MonitorConvergeTask, "MONITOR_CONVERGE_FAILED", "MONITOR_CONVERGE_RETRY_DEADLINE"},
		{biz.MonitorNoticeTask, "NOTIFICATION_DELIVERY_FAILED", "NOTIFICATION_RETRY_DEADLINE"},
		{biz.TelemetryTask, "ES_PROJECTION_FAILED", "ES_PROJECTION_RETRY_DEADLINE"},
		{"MAIL", "SMTP_DELIVERY_FAILED", "MAIL_RETRY_DEADLINE"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			c := enttest.NewEntClientForTest(t).Client()
			r := NewSystemRepo(m202Repository(t, c, "sqlite3"))
			now := r.Now()
			r.Now = func() time.Time { return now }
			ctx := context.Background()
			var row *ent.Outbox
			require.NoError(t, r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
				var err error
				row, err = tx.Outbox.Create().SetType(tc.kind).SetEventKey("FAKE_M405_FAILURE_" + tc.kind).SetPayloadCiphertext("FAKE_M405_NOT_USED").SetStatus(outbox.StatusRUNNING).SetAttempts(1).SetLeaseUntil(now.Add(biz.TaskLease)).SetNextAttemptAt(now).Save(ctx)
				if err != nil {
					return err
				}
				return RecordSystemTaskTx(ctx, tx, row, biz.TaskOptions{})
			}))
			job := &biz.TaskJob{ID: row.ID, Revision: row.Revision, Kind: tc.kind, Attempts: 1}
			require.NoError(t, r.FinishTask(ctx, job, now, errors.New("FAKE_M405_PRIVATE_ERROR"), ""))
			row = c.Outbox.GetX(ctx, row.ID)
			require.Equal(t, outbox.StatusRETRY, row.Status)
			require.Equal(t, tc.failed, row.LastError)
			require.NotContains(t, row.LastError, "PRIVATE_ERROR")
			now = now.Add(24 * time.Hour)
			job, err := r.ClaimTask(ctx, now, []string{tc.kind})
			require.NoError(t, err)
			require.Nil(t, job)
			row = c.Outbox.GetX(ctx, row.ID)
			require.Equal(t, outbox.StatusFAILED, row.Status)
			require.Equal(t, tc.deadline, row.LastError)
		})
	}
}
