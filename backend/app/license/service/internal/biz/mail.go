package biz

import (
	"cdn-go/pkg/mailer"
	"context"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"time"
)

// MailJob is transient worker data; only encrypted payloads are durable and tasks contain IDs only.
// 明文仅存在于消费者内存；队列只携带 outbox ID。
type MailJob struct {
	ID                uint64
	Attempt           int32
	ExpiresAt         time.Time
	Config            *mailer.SmtpConfig
	To, Subject, Body string
	LoadError         error
}

// Preserve the original cause in the worker error chain; never render untrusted SMTP reply text.
// 原始错误留在错误链；日志和页面仅显示可诊断的类别/协议状态码。
func MailFailure(err error) string {
	var smtp *textproto.Error
	if errors.As(err, &smtp) {
		return fmt.Sprintf("SMTP delivery failed (SMTP %d)", smtp.Code)
	}
	var network net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &network) && network.Timeout()) {
		return "SMTP delivery failed (timeout)"
	}
	return "SMTP delivery failed"
}

type TaskRepository interface {
	PendingMail(context.Context, time.Time, int) ([]uint64, error)
	LeaseMail(context.Context, uint64, time.Time, time.Duration) (*MailJob, error)
	CompleteMail(context.Context, *MailJob, time.Time, error) error
	TimeoutOrders(context.Context, time.Time, int) (int, error)
	CleanupCheckEvents(context.Context, time.Time, int) (int, error)
	CleanupIdempotency(context.Context, time.Time, int) (int, error)
}

// R-TASK-01: 1m, 5m, 15m, 30m then 30m until the durable 24h deadline.
// 重试使用持久化截止时间，进程重启不会重新获得 24 小时。
func MailRetryDelay(attempt int32) time.Duration {
	switch attempt {
	case 1:
		return time.Minute
	case 2:
		return 5 * time.Minute
	case 3:
		return 15 * time.Minute
	default:
		return 30 * time.Minute
	}
}
