package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"context"
	"crypto/rand"
	"encoding/json"
	"entgo.io/ent/dialect/sql"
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
	kind := "SMTP_TEST"
	if payload.VerificationID != 0 {
		kind = "EMAIL_VERIFICATION"
	}
	return tx.NotificationTask.Create().SetEventKey("mail:" + key).SetMessageType(kind).SetChannel("EMAIL").SetTargetMasked(biz.MaskNotificationTarget(payload.To)).SetTitle(payload.Subject).SetOutboxID(row.ID).Exec(ctx)
}

// ClaimMail locks one row, and rejects old code deliveries before connecting to SMTP. / 投递前重验验证码。
func (r *CustomerRepo) ClaimMail(ctx context.Context, now time.Time) (job *biz.MasterMailJob, err error) {
	for range 100 {
		found := false
		err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			q := tx.Outbox.Query().Where(outbox.TypeEQ("MAIL"), outbox.Or(outbox.And(outbox.StatusIn(outbox.StatusPENDING, outbox.StatusRETRY), outbox.NextAttemptAtLTE(now)), outbox.And(outbox.StatusEQ(outbox.StatusRUNNING), outbox.LeaseUntilLTE(now)))).Order(ent.Asc(outbox.FieldID)).Limit(1)
			if r.driver == "postgres" {
				q.ForUpdate(sql.WithLockAction(sql.SkipLocked))
			}
			row, e := q.First(ctx)
			if ent.IsNotFound(e) {
				return nil
			}
			if e != nil {
				return e
			}
			found = true
			expired := row.ExpiresAt != nil && !now.Before(*row.ExpiresAt)
			if row.FirstFailedAt != nil && !now.Before(row.FirstFailedAt.Add(24*time.Hour)) {
				return tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusFAILED).SetLastError("MAIL_RETRY_DEADLINE").Exec(ctx)
			}
			if expired {
				return tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusCANCELLED).SetLastError("VERIFICATION_EXPIRED").Exec(ctx)
			}
			if r.secrets == nil {
				return biz.CustomerError("MAIL_UNAVAILABLE")
			}
			raw, e := r.secrets.Open("master:mail-outbox:"+row.EventKey, row.PayloadCiphertext)
			if e != nil {
				return e
			}
			defer clear(raw)
			var mail biz.MasterMail
			if e = json.Unmarshal(raw, &mail); e != nil {
				return e
			}
			if mail.VerificationID != 0 {
				v, e := tx.EmailVerification.Get(ctx, mail.VerificationID)
				if e != nil && !ent.IsNotFound(e) {
					return e
				}
				valid := v != nil && v.CodeHash == mail.VerificationHash && biz.EmailCodeAvailable(now, v.ExpiresAt, v.Attempts, v.ConsumedAt != nil)
				if valid && v.OwnerID != 0 {
					state, e := tx.AccountSecurity.Query().Where(accountsecurity.UserIDEQ(v.OwnerID)).Only(ctx)
					if e != nil && !ent.IsNotFound(e) {
						return e
					}
					valid = state != nil && state.Version == v.SecurityVersion
				}
				if !valid {
					return tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusCANCELLED).SetLastError("VERIFICATION_STALE").Exec(ctx)
				}
			}
			if e = tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusRUNNING).SetLeaseUntil(now.Add(time.Minute)).AddAttempts(1).AddRevision(1).Exec(ctx); e != nil {
				return e
			}
			job = &biz.MasterMailJob{ID: row.ID, Revision: row.Revision + 1, Mail: mail}
			return nil
		})
		if err != nil || job != nil || !found {
			return job, err
		}
	}
	return nil, nil
}
func (r *CustomerRepo) FinishMail(ctx context.Context, job *biz.MasterMailJob, now time.Time, sendErr error) error {
	if job == nil {
		return biz.CustomerError("INVALID_REQUEST")
	}
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		q := tx.Outbox.Query().Where(outbox.IDEQ(job.ID))
		if r.driver == "postgres" {
			q.ForUpdate()
		}
		row, err := q.Only(ctx)
		if err != nil {
			return err
		}
		if row.Status != outbox.StatusRUNNING || row.Revision != job.Revision {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		u := tx.Outbox.UpdateOneID(row.ID).ClearLeaseUntil().AddRevision(1)
		if sendErr == nil {
			empty, err := r.secrets.Seal("master:mail-outbox:"+row.EventKey, []byte("{}"))
			if err != nil {
				return err
			}
			return u.SetStatus(outbox.StatusSUCCEEDED).SetCompletedAt(now).SetLastError("").SetPayloadCiphertext(empty).Exec(ctx)
		}
		// SMTP replies can echo credentials or message content; persist only a stable reason.
		u.SetLastError("SMTP_DELIVERY_FAILED").SetStatus(outbox.StatusRETRY).SetNextAttemptAt(now.Add(biz.MailRetryDelay(row.Attempts)))
		if row.FirstFailedAt == nil {
			u.SetFirstFailedAt(now)
		} else if !now.Before(row.FirstFailedAt.Add(24 * time.Hour)) {
			u.SetStatus(outbox.StatusFAILED)
		}
		return u.Exec(ctx)
	})
}
