package biz

import (
	"cdn-go/pkg/mailer"
	"context"
	"time"
)

type MasterMail struct {
	To               string `json:"to"`
	Subject          string `json:"subject"`
	Body             string `json:"body"`
	VerificationID   uint64 `json:"verificationId,omitempty"`
	VerificationHash string `json:"verificationHash,omitempty"`
}
type MasterMailJob struct {
	ID       uint64
	Revision uint64
	Mail     MasterMail
}

// MailDeliveryError preserves the cause without exposing SMTP reply contents. / 传播原始因果但不回显敏感回复。
type MailDeliveryError struct{ Cause error }

func (*MailDeliveryError) Error() string   { return "SMTP_DELIVERY_FAILED: retry persisted" }
func (e *MailDeliveryError) Unwrap() error { return e.Cause }

type MasterMailRepository interface {
	ClaimMail(context.Context, time.Time) (*MasterMailJob, error)
	FinishMail(context.Context, *MasterMailJob, time.Time, error) error
	SMTP(context.Context) (mailer.SmtpConfig, error)
}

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
