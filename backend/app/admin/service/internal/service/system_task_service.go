package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/hibiken/asynq"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/task"
)

// AuditLogArchiver 归档持久化接口 / Archive durable audit records.
type AuditLogArchiver interface {
	ArchiveExpired(context.Context, time.Time, string) (map[string]int, error)
}

// SystemTaskService 只处理代码注册的系统任务，不提供管理接口。
type SystemTaskService struct {
	log                 *bLogger.Helper
	auditLogArchiveRepo AuditLogArchiver
}

func NewSystemTaskService(ctx *bootstrap.Context, archive AuditLogArchiver) *SystemTaskService {
	return &SystemTaskService{log: ctx.NewLoggerHelper("system-task/service/admin-service"), auditLogArchiveRepo: archive}
}

// RegisterPeriodicTasks 注册固定系统任务 / Register code-defined system schedules.
func (s *SystemTaskService) RegisterPeriodicTasks(scheduler interface {
	NewPeriodicTask(string, string, any, ...asynq.Option) (string, error)
}) error {
	for _, entry := range []struct {
		cron, taskType string
		payload        any
	}{
		{task.AuditLogArchiveCronSpec, task.AuditLogArchiveTaskType, &task.AuditLogArchiveTaskData{}},
		{task.NotificationDeliverySweepCronSpec, task.NotificationDeliverySweepTaskType, &task.NotificationDeliverySweepTaskData{}},
	} {
		if _, err := scheduler.NewPeriodicTask(entry.cron, entry.taskType, entry.payload); err != nil {
			return fmt.Errorf("register system task %s: %w", entry.taskType, err)
		}
	}
	return nil
}

// AsyncAuditLogArchive 审计日志归档任务：把超过保留期的审计行导出为本地
// JSONL 文件后从库中删除（等保要求日志留存 ≥6 个月）。
// 目录：AUDIT_ARCHIVE_DIR（默认 ./data/audit-archive）；
// 保留天数：AUDIT_RETENTION_DAYS（默认 180）。
func (s *SystemTaskService) AsyncAuditLogArchive(taskType string, taskData *task.AuditLogArchiveTaskData) error {
	s.log.Infof(context.Background(), "AsyncAuditLogArchive [%s] [%+v]", taskType, taskData)

	if s.auditLogArchiveRepo == nil {
		return errors.New("audit log archive repo is not configured")
	}

	outDir := os.Getenv("AUDIT_ARCHIVE_DIR")
	if outDir == "" {
		outDir = "./data/audit-archive"
	}
	retentionDays := 180
	if v := os.Getenv("AUDIT_RETENTION_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			retentionDays = n
		}
	}
	before := time.Now().AddDate(0, 0, -retentionDays)

	ctx := appViewer.NewSystemViewerContext(context.Background())
	results, err := s.auditLogArchiveRepo.ArchiveExpired(ctx, before, outDir)
	if err != nil {
		s.log.Errorf(ctx, "audit log archive failed: %s", err.Error())
		return err
	}
	for table, n := range results {
		s.log.Infof(ctx, "audit log archived: %s -> %d rows (dir=%s)", table, n, outDir)
	}
	return nil
}
