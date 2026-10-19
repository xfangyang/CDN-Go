package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/systemtask"
	"context"
	"encoding/json"
	"fmt"
	"time"
)

func (r *SystemRepo) OwnsNotificationDelivery(ctx context.Context, id uint32) (bool, error) {
	return r.client.SystemTask.Query().Where(systemtask.ResourceTypeEQ("notification_delivery"), systemtask.ResourceIDEQ(fmt.Sprint(id))).Exist(ctx)
}

// LoadTaskPayload rejects lost/cancelled leases before reading sensitive delivery material.
func (r *SystemRepo) LoadTaskPayload(ctx context.Context, job *biz.TaskJob) ([]byte, error) {
	stop, err := r.CheckpointTask(ctx, job, r.Now())
	if err != nil {
		return nil, err
	}
	if stop {
		return nil, &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
	}
	return r.openTaskPayload(ctx, job)
}
func (r *SystemRepo) openTaskPayload(ctx context.Context, job *biz.TaskJob) ([]byte, error) {
	row, err := r.client.Outbox.Query().Where(outbox.IDEQ(job.ID), outbox.StatusEQ(outbox.StatusRUNNING), outbox.RevisionEQ(job.Revision)).Only(ctx)
	if err != nil {
		return nil, err
	}
	aad := biz.NotificationAAD(row.EventKey)
	if row.Type == "MAIL" {
		aad = "master:mail-outbox:" + row.EventKey
	}
	return r.secrets.Open(aad, row.PayloadCiphertext)
}

// RecheckTaskMail is also used immediately before SMTP: a retry never sends superseded codes.
func (r *CustomerRepo) RecheckTaskMail(ctx context.Context, job *biz.TaskJob, mail biz.MasterMail, now time.Time) (string, error) {
	row, err := r.client.Outbox.Get(ctx, job.ID)
	if err != nil {
		return "", err
	}
	if row.ExpiresAt != nil && !now.Before(*row.ExpiresAt) {
		return "VERIFICATION_EXPIRED", nil
	}
	if mail.VerificationID == 0 {
		return "", nil
	}
	v, err := r.client.EmailVerification.Get(ctx, mail.VerificationID)
	if err != nil && !ent.IsNotFound(err) {
		return "", err
	}
	valid := v != nil && v.CodeHash == mail.VerificationHash && biz.EmailCodeAvailable(now, v.ExpiresAt, v.Attempts, v.ConsumedAt != nil)
	if valid && v.OwnerID != 0 {
		state, e := r.client.AccountSecurity.Query().Where(accountsecurity.UserIDEQ(v.OwnerID)).Only(ctx)
		if e != nil && !ent.IsNotFound(e) {
			return "", e
		}
		valid = state != nil && state.Version == v.SecurityVersion
	}
	if !valid {
		return "VERIFICATION_STALE", nil
	}
	return "", nil
}
func (r *SystemRepo) DecodeSystemTask(ctx context.Context, job *biz.TaskJob) (*biz.SystemNotificationJob, error) {
	raw, err := r.LoadTaskPayload(ctx, job)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	payload := biz.SystemPayload{}
	if err = json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	return &biz.SystemNotificationJob{ID: job.ID, Revision: job.Revision, Kind: job.Kind, Attempts: job.Attempts, Payload: payload}, nil
}
