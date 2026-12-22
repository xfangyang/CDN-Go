package server

import (
	"fmt"
	"github.com/go-kratos/kratos/v2/log"

	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bootstrapAsynq "github.com/tx7do/kratos-bootstrap/transport/asynq"
	asynqServer "github.com/tx7do/kratos-transport/transport/asynq"

	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/service"
	masterTask "cdn-go/app/admin/service/internal/task"
	"github.com/hibiken/asynq"
	"time"

	"cdn-go/pkg/task"
)

// NewAsynqServer creates a new asynq server.
func NewAsynqServer(ctx *bootstrap.Context, taskService *service.SystemTaskService, internalMessageService *service.InternalMessageService, notificationService *service.NotificationService, mailTasks ...*masterTask.MailTasks) (*asynqServer.Server, error) {
	cfg := data.TaskQueueConfig(ctx)

	if cfg == nil {
		return nil, fmt.Errorf("asynq configuration is required for task process")
	}

	redisOpt, err := data.TaskRedisConnOpt(cfg)
	if err != nil {
		return nil, err
	}
	srv := bootstrapAsynq.NewAsynqServer(
		cfg,
		asynqServer.WithEnableKeepAlive(false),
		asynqServer.WithRedisConnOpt(redisOpt),
		asynqServer.WithGracefullyShutdown(true),
	)

	// 注册审计日志归档任务 handler（等保 ≥6 个月留存：超期行导出 JSONL 后删除）。
	// 周期调度由 SystemTaskService 的固定登记表注册。
	if err = asynqServer.RegisterSubscriber(srv, task.AuditLogArchiveTaskType, taskService.AsyncAuditLogArchive); err != nil {
		log.Error(err)
		return nil, err
	}

	// 注册站内信广播任务 handler。该任务为一次性投递任务（非周期），
	// 由 InternalMessageService.SendMessage 在消息落库后入队，handler 从 DB 取回消息本体后执行 fan-out。
	// 重试幂等性由 (message_id, recipient_user_id) 唯一约束 + CreateBulk 的 ON CONFLICT DO NOTHING 保证。
	if err = asynqServer.RegisterSubscriberWithCtx(srv, task.BroadcastMessageTaskType, internalMessageService.AsyncBroadcastMessageWithContext); err != nil {
		log.Error(err)
		return nil, err
	}

	// 注册通知异步派发 handler（找回密码/换绑验证码的 SMTP 投递）。
	// 用 WithCtx 变体：asynq 的任务 ctx 带着 asynq.Timeout 的 deadline，而 mailer 走 DialContext
	// 拨号——只有把 ctx 传到 Send，超时才真能掐断一次卡死的 SMTP 握手（否则任务超时只杀任务不杀连接）。
	// 重试幂等性由台账状态把关：status 已非 SENDING 即视为已处理（见 AsyncNotificationDispatch）。
	if err = asynqServer.RegisterSubscriberWithCtx(srv, task.NotificationDispatchTaskType, notificationService.AsyncNotificationDispatch); err != nil {
		log.Error(err)
		return nil, err
	}

	// 通知台账超时清扫 handler（系统级常驻任务，不写入 sys_tasks 表）。
	// 周期调度由固定的系统任务登记表注册。
	// 它结算的是"再也不会有结论"的 SENDING 行（进程死在拨号中途 / 结论回写失败 / 队列没有消费者）。
	if err = asynqServer.RegisterSubscriber(srv, task.NotificationDeliverySweepTaskType, notificationService.AsyncDeliverySweep); err != nil {
		log.Error(err)
		return nil, err
	}

	if err = asynqServer.RegisterSubscriberWithCtx(srv, task.IdempotencyCleanupTaskType, taskService.AsyncIdempotencyCleanup); err != nil {
		return nil, err
	}

	// 注册代码定义的系统定时任务
	if len(mailTasks) == 1 && mailTasks[0] != nil {
		if license := mailTasks[0].License; license != nil {
			if err = asynqServer.RegisterSubscriberWithCtx(srv, masterTask.LicenseCheckType, license.Check); err != nil {
				return nil, err
			}
			if _, err = srv.NewPeriodicTask("@every 5m", masterTask.LicenseCheckType, &struct{}{}, asynq.Unique(5*time.Minute), asynq.Timeout(30*time.Second), asynq.MaxRetry(0)); err != nil {
				return nil, err
			}
		}
		if arrears := mailTasks[0].Arrears; arrears != nil {
			if err = asynqServer.RegisterSubscriberWithCtx(srv, masterTask.ArrearsType, arrears); err != nil {
				return nil, err
			}
			if _, err = srv.NewPeriodicTask("@every 5m", masterTask.ArrearsType, &struct{}{}, asynq.Unique(5*time.Minute), asynq.Timeout(45*time.Second), asynq.MaxRetry(0)); err != nil {
				return nil, err
			}
		}
		if expiry := mailTasks[0].PackageExpiry; expiry != nil {
			if err = asynqServer.RegisterSubscriberWithCtx(srv, masterTask.PackageExpiryType, expiry); err != nil {
				return nil, err
			}
			if _, err = srv.NewPeriodicTask("@every 1m", masterTask.PackageExpiryType, &struct{}{}, asynq.Unique(time.Minute), asynq.Timeout(45*time.Second), asynq.MaxRetry(0)); err != nil {
				return nil, err
			}
		}
		if usage := mailTasks[0].PackageUsage; usage != nil {
			if err = asynqServer.RegisterSubscriberWithCtx(srv, masterTask.PackageUsageType, usage); err != nil {
				return nil, err
			}
			if _, err = srv.NewPeriodicTask("@every 1m", masterTask.PackageUsageType, &struct{}{}, asynq.Unique(time.Minute), asynq.Timeout(45*time.Second), asynq.MaxRetry(0)); err != nil {
				return nil, err
			}
		}
		if sync := mailTasks[0].WafSync; sync != nil {
			if err = asynqServer.RegisterSubscriberWithCtx(srv, masterTask.WafSyncType, sync); err != nil {
				return nil, err
			}
			if _, err = srv.NewPeriodicTask("@every 1m", masterTask.WafSyncType, &struct{}{}, asynq.Unique(time.Minute), asynq.Timeout(5*time.Minute), asynq.MaxRetry(0)); err != nil {
				return nil, err
			}
		}
		if export := mailTasks[0].LogDownload; export != nil {
			if err = asynqServer.RegisterSubscriberWithCtx(srv, masterTask.LogDownloadType, export); err != nil {
				return nil, err
			}
			// Shorter than the row lease, so a file is never built twice at once.
			if _, err = srv.NewPeriodicTask("@every 5s", masterTask.LogDownloadType, &struct{}{}, asynq.Unique(5*time.Second), asynq.Timeout(14*time.Minute), asynq.MaxRetry(0)); err != nil {
				return nil, err
			}
		}
		if mailTasks[0].SystemDispatch != nil {
			if err = asynqServer.RegisterSubscriberWithCtx(srv, masterTask.SystemDispatchType, mailTasks[0].SystemDispatch); err != nil {
				return nil, err
			}
			if _, err = srv.NewPeriodicTask("@every 2s", masterTask.SystemDispatchType, &struct{}{}, asynq.Unique(2*time.Second), asynq.Timeout(45*time.Second), asynq.MaxRetry(0)); err != nil {
				return nil, err
			}
		}
		if err = asynqServer.RegisterSubscriberWithCtx(srv, masterTask.MailDispatchType, mailTasks[0].Dispatch); err != nil {
			return nil, err
		}
		if _, err = srv.NewPeriodicTask("@every 2s", masterTask.MailDispatchType, &struct{}{}, asynq.Unique(2*time.Second), asynq.Timeout(45*time.Second), asynq.MaxRetry(0)); err != nil {
			return nil, err
		}
	}
	if err = taskService.RegisterPeriodicTasks(srv); err != nil {
		log.Error(err)
		return nil, err
	}

	return srv, nil
}
