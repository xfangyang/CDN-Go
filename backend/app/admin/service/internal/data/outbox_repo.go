package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"context"
	"crypto/rand"
	"encoding/json"
	"time"
)

func (r *CustomerRepo) enqueueMasterMail(ctx context.Context, tx *ent.Tx, payload biz.MasterMail, expires *time.Time) error {
	if r.secrets == nil {
		return biz.CustomerError("MAIL_UNAVAILABLE")
	}
	key := rand.Text()
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	defer clear(raw)
	sealed, err := r.secrets.Seal("master:mail-outbox:"+key, raw)
	if err != nil {
		return err
	}
	row, err := tx.Outbox.Create().SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Now()).SetNillableExpiresAt(expires).Save(ctx)
	if err != nil {
		return err
	}
	if err = RecordSystemTaskTx(ctx, tx, row, biz.TaskOptions{}); err != nil {
		return err
	}
	kind := "SMTP_TEST"
	if payload.VerificationID != 0 {
		kind = "EMAIL_VERIFICATION"
	}
	return tx.NotificationTask.Create().SetEventKey("mail:" + key).SetMessageType(kind).SetChannel("EMAIL").SetTargetMasked(biz.MaskNotificationTarget(payload.To)).SetTitle(payload.Subject).SetOutboxID(row.ID).Exec(ctx)
}

// ClaimMail retains the domain adapter while sharing the generic lifecycle.
func (r *CustomerRepo) ClaimMail(ctx context.Context, now time.Time) (*biz.MasterMailJob, error) {
	repo := NewSystemRepo(r)
	for range 100 {
		job, err := repo.ClaimTask(ctx, now, []string{"MAIL"})
		if err != nil || job == nil {
			return nil, err
		}
		raw, err := repo.openTaskPayload(ctx, job)
		if err != nil {
			return nil, err
		}
		var mail biz.MasterMail
		err = json.Unmarshal(raw, &mail)
		clear(raw)
		if err != nil {
			return nil, err
		}
		reason, err := r.RecheckTaskMail(ctx, job, mail, now)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			if err = repo.FinishTask(ctx, job, now, nil, reason); err != nil {
				return nil, err
			}
			continue
		}
		return &biz.MasterMailJob{ID: job.ID, Revision: job.Revision, Mail: mail}, nil
	}
	return nil, nil
}
func (r *CustomerRepo) FinishMail(ctx context.Context, job *biz.MasterMailJob, now time.Time, sendErr error) error {
	if job == nil {
		return biz.CustomerError("INVALID_REQUEST")
	}
	return NewSystemRepo(r).FinishTask(ctx, &biz.TaskJob{ID: job.ID, Revision: job.Revision, Kind: "MAIL"}, now, sendErr, "")
}
