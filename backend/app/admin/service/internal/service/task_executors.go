package service

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/notification"
	masterTask "cdn-go/app/admin/service/internal/task"
	"cdn-go/pkg/mailer"
	"context"
	"encoding/json"
)

// NewTaskRunner is wired only in cdn-master task, never in the API process.
func NewTaskRunner(repo *data.SystemRepo, sender *notification.Registry, messages *InternalMessageService, notifications *NotificationService, configs ...*biz.ConfigBuild) (*masterTask.Runner, error) {
	notifications.persistentTasks = repo
	registry := masterTask.NewRegistry()
	if err := registry.Register("MAIL", func(ctx context.Context, job *biz.TaskJob) error {
		raw, err := repo.LoadTaskPayload(ctx, job)
		if err != nil {
			return err
		}
		defer clear(raw)
		var mail biz.MasterMail
		if err = json.Unmarshal(raw, &mail); err != nil {
			return err
		}
		reason, err := repo.RecheckTaskMail(ctx, job, mail, repo.Now())
		if err != nil {
			return err
		}
		if reason != "" {
			return &biz.TaskCancellation{Reason: reason}
		}
		cfg, err := repo.SMTP(ctx)
		if err != nil {
			return err
		}
		if stop, err := repo.CheckpointTask(ctx, job, repo.Now()); err != nil {
			return err
		} else if stop {
			return &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
		}
		return mailer.SendMail(ctx, cfg, []string{mail.To}, mail.Subject, mail.Body)
	}); err != nil {
		return nil, err
	}
	for _, kind := range []string{"CDN_NOTIFICATION", "INTERNAL_FANOUT", "LEGACY_NOTIFICATION"} {
		if err := registry.Register(kind, func(ctx context.Context, job *biz.TaskJob) error {
			intent, err := repo.DecodeSystemTask(ctx, job)
			if err != nil {
				return err
			}
			reason, err := repo.RecheckSystemNotification(ctx, intent)
			if err != nil {
				return err
			}
			if reason != "" {
				return &biz.TaskCancellation{Reason: reason}
			}
			if stop, err := repo.CheckpointTask(ctx, job, repo.Now()); err != nil {
				return err
			} else if stop {
				return &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
			}
			switch job.Kind {
			case "CDN_NOTIFICATION":
				return sender.Send(ctx, intent.Payload.Notification)
			case "INTERNAL_FANOUT":
				return messages.DeliverSystemOutbox(ctx, intent)
			default:
				return notifications.DeliverSystemOutbox(ctx, intent)
			}
		}); err != nil {
			return nil, err
		}
	}
	if len(configs) == 1 && configs[0] != nil {
		if err := registry.Register(biz.ConfigBuildTask, func(ctx context.Context, job *biz.TaskJob) error {
			raw, e := repo.LoadTaskPayload(ctx, job)
			if e != nil {
				return e
			}
			defer clear(raw)
			var in biz.ConfigBuildInput
			if e = json.Unmarshal(raw, &in); e != nil {
				return e
			}
			return configs[0].Execute(ctx, job, in)
		}); err != nil {
			return nil, err
		}
	}
	return masterTask.NewRunner(repo, registry), nil
}
