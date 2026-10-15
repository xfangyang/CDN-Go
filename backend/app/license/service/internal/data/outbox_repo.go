package data

import (
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/outbox"
	"context"
	"encoding/json"
	"time"
)

func (r *StoreRepo) PendingMail(ctx context.Context, now time.Time, limit int) ([]uint64, error) {
	if limit < 1 || limit > 1000 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	return r.data.Client.Outbox.Query().Where(outbox.TopicEQ("mail"), outbox.StatusIn(outbox.StatusPENDING, outbox.StatusRETRY, outbox.StatusRUNNING), outbox.NextAttemptAtLTE(now)).Order(outbox.ByID()).Limit(limit).IDs(ctx)
}
func (r *StoreRepo) LeaseMail(ctx context.Context, id uint64, now time.Time, lease time.Duration) (job *biz.MailJob, err error) {
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		row, e := tx.Outbox.Query().Where(outbox.IDEQ(id)).ForUpdate().Only(ctx)
		if ent.IsNotFound(e) {
			return nil
		}
		if e != nil {
			return e
		}
		if row.Topic != "mail" || (row.Status != outbox.StatusPENDING && row.Status != outbox.StatusRETRY && row.Status != outbox.StatusRUNNING) || row.NextAttemptAt.After(now) {
			return nil
		}
		if !now.Before(row.ExpiresAt) {
			return tx.Outbox.UpdateOneID(id).SetStatus(outbox.StatusFAILED).SetLastError("SMTP delivery exceeded retry deadline").Exec(ctx)
		}
		next := now.Add(lease)
		if row.ExpiresAt.Before(next) {
			next = row.ExpiresAt
		}
		if e = tx.Outbox.UpdateOneID(id).SetStatus(outbox.StatusRUNNING).AddAttempts(1).SetNextAttemptAt(next).Exec(ctx); e != nil {
			return e
		}
		job = &biz.MailJob{ID: id, Attempt: row.Attempts + 1, ExpiresAt: row.ExpiresAt}
		raw, e := r.data.secrets.Decrypt(biz.SecretRef{Purpose: biz.OutboxPayload, ID: id}, row.PayloadCiphertext)
		if e != nil {
			job.LoadError = e
			return nil
		}
		defer clear(raw)
		var payload mailPayload
		if e = json.Unmarshal(raw, &payload); e != nil {
			job.LoadError = e
			return nil
		}
		job.Config = payload.Config
		job.To = payload.To
		job.Subject = payload.Subject
		job.Body = payload.Body
		return nil
	})
	if err != nil {
		return nil, err
	}
	return job, nil
}
func (r *StoreRepo) CompleteMail(ctx context.Context, job *biz.MailJob, now time.Time, sendErr error) error {
	if job == nil {
		return biz.AdminError("INVALID_REQUEST")
	}
	return r.transaction(ctx, func(tx *ent.Tx) error {
		row, err := tx.Outbox.Query().Where(outbox.IDEQ(job.ID)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		if row.Status != outbox.StatusRUNNING || row.Attempts != job.Attempt {
			return nil
		}
		u := tx.Outbox.UpdateOneID(row.ID)
		if sendErr == nil {
			empty, err := r.data.secrets.Encrypt(biz.SecretRef{Purpose: biz.OutboxPayload, ID: row.ID}, []byte("{}"))
			if err != nil {
				return err
			}
			return u.SetStatus(outbox.StatusSUCCEEDED).SetLastError("").SetPayloadCiphertext(empty).Exec(ctx)
		}
		// SMTP replies can contain credentials or message content; store a stable sanitized error only.
		// 服务器响应可能含敏感内容，失败列表不回显原始 SMTP 回复。
		u.SetLastError(biz.MailFailure(sendErr))
		next := now.Add(biz.MailRetryDelay(job.Attempt))
		if !next.Before(row.ExpiresAt) {
			next = row.ExpiresAt
		}
		if !now.Before(row.ExpiresAt) {
			u.SetStatus(outbox.StatusFAILED)
		} else {
			u.SetStatus(outbox.StatusRETRY).SetNextAttemptAt(next)
		}
		return u.Exec(ctx)
	})
}
