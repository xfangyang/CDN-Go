package task

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/mailer"
	"context"
	"time"
)

const MailDispatchType = "cdn:mail:dispatch"

type MailTasks struct {
	License         *LicenseTasks
	Repo            biz.MasterMailRepository
	Now             func() time.Time
	Send            func(context.Context, mailer.SmtpConfig, []string, string, string) error
	SystemDispatch  func(context.Context, string, *struct{}) error
	UnifiedDispatch func(context.Context, string, *struct{}) error
	Arrears         func(context.Context, string, *struct{}) error
	PackageExpiry   func(context.Context, string, *struct{}) error
	PackageUsage    func(context.Context, string, *struct{}) error
	WafSync         func(context.Context, string, *struct{}) error
	LogDownload     func(context.Context, string, *struct{}) error
}

func NewMailTasks(repo biz.MasterMailRepository) *MailTasks {
	return &MailTasks{Repo: repo, Now: func() time.Time { return time.Now().UTC() }, Send: mailer.SendMail}
}

// Dispatch runs only in task, with persistent row leases and conditional completion. / 进程崩溃后可接续。
func (t *MailTasks) Dispatch(ctx context.Context, kind string, payload *struct{}) error {
	if t.UnifiedDispatch != nil {
		return t.UnifiedDispatch(ctx, kind, payload)
	}
	for range 20 {
		if err := ctx.Err(); err != nil {
			return err
		}
		job, err := t.Repo.ClaimMail(ctx, t.Now())
		if err != nil {
			return err
		}
		if job == nil {
			return nil
		}
		cfg, sendErr := t.Repo.SMTP(ctx)
		if sendErr == nil {
			sendErr = t.Send(ctx, cfg, []string{job.Mail.To}, job.Mail.Subject, job.Mail.Body)
		}
		// Completion survives a caller timeout but remains bounded. / 持久化结果脱离任务取消。
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		finishErr := t.Repo.FinishMail(finishCtx, job, t.Now(), sendErr)
		cancel()
		if finishErr != nil {
			return finishErr
		}
		if sendErr != nil {
			return &biz.MailDeliveryError{Cause: sendErr}
		}
	}
	return nil
}
