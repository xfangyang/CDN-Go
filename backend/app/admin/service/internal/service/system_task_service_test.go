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

type recordedSystemSchedule struct{ cron, taskType string }

type systemSchedulerStub struct {
	entries []recordedSystemSchedule
	err     error
}

func (s *systemSchedulerStub) NewPeriodicTask(cron, taskType string, _ any, _ ...asynq.Option) (string, error) {
	s.entries = append(s.entries, recordedSystemSchedule{cron, taskType})
	return "fake-schedule", s.err
}

// M0-02: 只注册审计归档与通知台账清扫，不再从数据库装载自定义定时任务。
func TestSystemTaskService_RegistersFixedSchedules(t *testing.T) {
	scheduler := &systemSchedulerStub{}
	require.NoError(t, (&SystemTaskService{}).RegisterPeriodicTasks(scheduler))
	require.Equal(t, []recordedSystemSchedule{
		{task.AuditLogArchiveCronSpec, task.AuditLogArchiveTaskType},
		{task.NotificationDeliverySweepCronSpec, task.NotificationDeliverySweepTaskType},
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
