package task

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/mailer"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type testMailRepo struct {
	claims, finishes                        int
	claimErr, smtpErr, finishErr, delivered error
	job                                     *biz.MasterMailJob
	finishContextErr                        error
}

func (r *testMailRepo) ClaimMail(context.Context, time.Time) (*biz.MasterMailJob, error) {
	r.claims++
	if r.claims > 1 {
		return nil, nil
	}
	return r.job, r.claimErr
}
func (r *testMailRepo) SMTP(context.Context) (mailer.SmtpConfig, error) {
	return mailer.SmtpConfig{Host: "test-only.example.invalid", Port: 2525}, r.smtpErr
}
func (r *testMailRepo) FinishMail(ctx context.Context, _ *biz.MasterMailJob, _ time.Time, err error) error {
	r.finishes++
	r.finishContextErr = ctx.Err()
	r.delivered = err
	return r.finishErr
}

// R-AUTH-03/04, §6.4: only task sends; every attempted delivery has a durable result.
func TestM202MailDispatchPersistsOutcome_R_AUTH_03_04(t *testing.T) {
	injected := errors.New("test-only SMTP failure, never expose server replies")
	for _, name := range []string{"success", "empty", "claim-failed", "smtp-config-failed", "send-failed", "finish-failed", "cancel-during-send", "already-cancelled"} {
		t.Run(name, func(t *testing.T) {
			r := &testMailRepo{job: &biz.MasterMailJob{ID: 1, Revision: 2, Mail: biz.MasterMail{To: "test-only@example.invalid", Subject: "test-only", Body: "test-only body"}}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			sends := 0
			task := NewMailTasks(r)
			task.Send = func(ctx context.Context, cfg mailer.SmtpConfig, to []string, subject, body string) error {
				sends++
				require.Equal(t, "test-only.example.invalid", cfg.Host)
				require.Equal(t, []string{r.job.Mail.To}, to)
				require.Equal(t, r.job.Mail.Subject, subject)
				require.Equal(t, r.job.Mail.Body, body)
				if name == "cancel-during-send" {
					cancel()
					return ctx.Err()
				}
				if name == "send-failed" {
					return injected
				}
				return nil
			}
			switch name {
			case "empty":
				r.job = nil
			case "claim-failed":
				r.claimErr = injected
			case "smtp-config-failed":
				r.smtpErr = injected
			case "finish-failed":
				r.finishErr = injected
			case "already-cancelled":
				cancel()
			}
			err := task.Dispatch(ctx, MailDispatchType, nil)
			if name == "success" || name == "empty" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			if name == "claim-failed" || name == "empty" || name == "already-cancelled" {
				require.Zero(t, r.finishes)
				require.Zero(t, sends)
				return
			}
			require.Equal(t, 1, r.finishes)
			require.NoError(t, r.finishContextErr)
			if name == "smtp-config-failed" {
				require.Zero(t, sends)
			} else {
				require.Equal(t, 1, sends)
			}
			if name == "send-failed" || name == "smtp-config-failed" {
				require.ErrorIs(t, err, injected)
				require.Equal(t, "SMTP_DELIVERY_FAILED: retry persisted", err.Error())
			}
			if name == "cancel-during-send" {
				require.ErrorIs(t, r.delivered, context.Canceled)
			}
		})
	}
}
