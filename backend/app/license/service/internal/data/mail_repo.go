package data

import (
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/pkg/mailer"
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"time"
)

type mailPayload struct {
	Config            *mailer.SmtpConfig
	To, Subject, Body string
}

func advisory(ctx context.Context, tx *ent.Tx, key string) error {
	rows, err := tx.QueryContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", key)
	if err != nil {
		return err
	}
	return rows.Close()
}
func reserveOutboxID(ctx context.Context, tx *ent.Tx) (id uint64, err error) {
	rows, err := tx.QueryContext(ctx, "SELECT nextval(pg_get_serial_sequence('lic_outbox','id'))")
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if !rows.Next() {
		return 0, biz.AdminError("UNAVAILABLE")
	}
	err = rows.Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, rows.Err()
}
func (r *StoreRepo) enqueueMail(ctx context.Context, tx *ent.Tx, to, subject, body string, now time.Time) error {
	cfg, err := r.smtpConfig(ctx, tx)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(mailPayload{cfg, to, subject, body})
	if err != nil {
		return err
	}
	defer clear(payload)
	id, err := reserveOutboxID(ctx, tx)
	if err != nil {
		return err
	}
	cipher, err := r.data.secrets.Encrypt(biz.SecretRef{Purpose: biz.OutboxPayload, ID: id}, payload)
	if err != nil {
		return err
	}
	return tx.Outbox.Create().SetID(id).SetTopic("mail").SetDeduplicationKey(uuid.NewString()).SetPayloadCiphertext(cipher).SetNextAttemptAt(now).SetExpiresAt(now.Add(24 * time.Hour)).Exec(ctx)
}
func (r *StoreRepo) TestStoreMail(ctx context.Context, actor uint64, email string, now time.Time) error {
	to, err := biz.NormalizeEmail(email)
	if err != nil {
		return err
	}
	return r.transaction(ctx, func(tx *ent.Tx) error {
		if err := r.enqueueMail(ctx, tx, to, "CDN-Go SMTP test", "This is a CDN-Go SMTP configuration test.", now); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "store:test-mail", "", 0, 0, map[string]string{})
	})
}
