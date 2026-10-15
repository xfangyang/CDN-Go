package task

import (
	"cdn-go/app/license/service/internal/biz"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hibiken/asynq"
	"time"
)

const Queue = "license"
const MailType = "license:mail"
const DispatchType = "license:outbox-dispatch"
const OrderTimeoutType = "license:order-timeout"
const CheckCleanupType = "license:check-cleanup"
const IdempotencyCleanupType = "license:idempotency-cleanup"

type Enqueue func(context.Context, *asynq.Task, ...asynq.Option) error
type Tasks struct {
	Repo    biz.TaskRepository
	Enqueue Enqueue
	Send    func(context.Context, *biz.MailJob) error
	Now     func() time.Time
	Config  Config
}
type MailPayload struct {
	ID uint64 `json:"id,string"`
}
type mailError struct{ cause error }

func (e mailError) Error() string { return biz.MailFailure(e.cause) }
func (e mailError) Unwrap() error { return e.cause }

func (t *Tasks) Mail(ctx context.Context, task *asynq.Task) error {
	var p MailPayload
	if err := json.Unmarshal(task.Payload(), &p); err != nil || p.ID == 0 {
		return fmt.Errorf("invalid license mail task")
	}
	job, err := t.Repo.LeaseMail(ctx, p.ID, t.Now().UTC(), 3*time.Minute)
	if err != nil {
		return err
	}
	if job == nil {
		return nil
	}
	sendErr := job.LoadError
	if sendErr == nil {
		sending, cancel := context.WithTimeout(ctx, 30*time.Second)
		sendErr = t.Send(sending, job)
		cancel()
	}
	if err = t.Repo.CompleteMail(ctx, job, t.Now().UTC(), sendErr); err != nil {
		if sendErr != nil {
			return errors.Join(err, mailError{sendErr})
		}
		return err
	}
	if sendErr != nil {
		return mailError{sendErr}
	}
	return nil
}
func NewMail(id uint64) (*asynq.Task, error) {
	raw, err := json.Marshal(MailPayload{ID: id})
	if err != nil {
		return nil, err
	}
	return asynq.NewTask(MailType, raw), nil
}
