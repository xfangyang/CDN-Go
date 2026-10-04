package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	crudViewer "github.com/tx7do/go-crud/viewer"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	"cdn-go/pkg/task"
)

type recordedSystemSchedule struct {
	cron, taskType string
	uniqueFor      time.Duration
}

type systemSchedulerStub struct {
	entries []recordedSystemSchedule
	err     error
}

func (s *systemSchedulerStub) NewPeriodicTask(cron, taskType string, _ any, opts ...asynq.Option) (string, error) {
	var uniqueFor time.Duration
	for _, opt := range opts {
		if opt.Type() == asynq.UniqueOpt {
			uniqueFor = opt.Value().(time.Duration)
		}
	}
	s.entries = append(s.entries, recordedSystemSchedule{cron, taskType, uniqueFor})
	return "fake-schedule", s.err
}

// M0-R1：三个周期任务均带去重选项，不从数据库装载任务。 / All three code-defined schedules deduplicate.
func TestSystemTaskService_RegistersFixedSchedules(t *testing.T) {
	scheduler := &systemSchedulerStub{}
	require.NoError(t, (&SystemTaskService{}).RegisterPeriodicTasks(scheduler))
	require.Equal(t, []recordedSystemSchedule{
		{task.AuditLogArchiveCronSpec, task.AuditLogArchiveTaskType, 24 * time.Hour},
		{task.NotificationDeliverySweepCronSpec, task.NotificationDeliverySweepTaskType, 5 * time.Minute},
		{task.IdempotencyCleanupCronSpec, task.IdempotencyCleanupTaskType, time.Hour},
	}, scheduler.entries)
	wantErr := errors.New("fake scheduler failure")
	scheduler = &systemSchedulerStub{err: wantErr}
	require.ErrorIs(t, (&SystemTaskService{}).RegisterPeriodicTasks(scheduler), wantErr)
	require.Len(t, scheduler.entries, 1)
}

type auditArchiverStub struct {
	ctx    context.Context
	before time.Time
	dir    string
	err    error
}

func (a *auditArchiverStub) ArchiveExpired(ctx context.Context, before time.Time, dir string) (map[string]int, error) {
	a.ctx, a.before, a.dir = ctx, before, dir
	return map[string]int{"fake_audit": 1}, a.err
}

// M0-02: 保留系统身份与保留期设置，归档失败必须返回给任务消费者。
func TestSystemTaskService_AuditArchiveConfigurationAndFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AUDIT_ARCHIVE_DIR", dir)
	t.Setenv("AUDIT_RETENTION_DAYS", "7")
	archive := &auditArchiverStub{}
	svc := &SystemTaskService{log: bLogger.NewHelper(bLogger.NopLogger()), auditLogArchiveRepo: archive}
	start := time.Now().AddDate(0, 0, -7)
	require.NoError(t, svc.AsyncAuditLogArchive(task.AuditLogArchiveTaskType, &task.AuditLogArchiveTaskData{}))
	require.WithinDuration(t, start, archive.before, time.Second)
	require.Equal(t, dir, archive.dir)
	v, ok := crudViewer.FromContext(archive.ctx)
	require.True(t, ok)
	require.True(t, v.IsSystemContext())
	wantErr := errors.New("fake archive sync or close failure")
	archive.err = wantErr
	require.ErrorIs(t, svc.AsyncAuditLogArchive(task.AuditLogArchiveTaskType, &task.AuditLogArchiveTaskData{}), wantErr)
	svc.auditLogArchiveRepo = nil
	require.Error(t, svc.AsyncAuditLogArchive(task.AuditLogArchiveTaskType, &task.AuditLogArchiveTaskData{}))
}

type cleanupFunc func(context.Context, int) (int64, error)

func (f cleanupFunc) DeleteExpired(ctx context.Context, limit int) (int64, error) {
	return f(ctx, limit)
}

// M0-R1：清理分批运行、传递错误且可以取消。 / Cleanup batches, propagates failures and honors cancellation.
func TestM0R1IdempotencyCleanupBatches(t *testing.T) {
	calls := 0
	svc := &SystemTaskService{log: bLogger.NewHelper(bLogger.NopLogger()), idempotencyCleaner: cleanupFunc(func(ctx context.Context, limit int) (int64, error) {
		require.Equal(t, 1000, limit)
		_, hasDeadline := ctx.Deadline()
		require.True(t, hasDeadline)
		calls++
		if calls == 1 {
			return 1000, nil
		}
		return 2, nil
	})}
	require.NoError(t, svc.AsyncIdempotencyCleanup(context.Background(), "", nil))
	require.Equal(t, 2, calls)
	failure := errors.New("test-only cleanup failure")
	svc.idempotencyCleaner = cleanupFunc(func(context.Context, int) (int64, error) { return 0, failure })
	require.ErrorIs(t, svc.AsyncIdempotencyCleanup(context.Background(), "", nil), failure)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, svc.AsyncIdempotencyCleanup(canceled, "", nil), context.Canceled)
}
