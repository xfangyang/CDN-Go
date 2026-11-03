package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/emailverification"
	"context"
	"encoding/json"
	"math"
	"time"
)

// A MAIL label alone is not a recovery exemption: inspect the encrypted intent and its purpose.
func (r *SystemRepo) taskRecovery(ctx context.Context, c *ent.Client, row *ent.Outbox) (bool, error) {
	if row.Type != "MAIL" {
		return false, nil
	}
	raw, err := r.secrets.Open("master:mail-outbox:"+row.EventKey, row.PayloadCiphertext)
	if err != nil {
		return false, nil // Invalid payloads never receive the recovery exemption; the executor records their failure when licensed.
	}
	defer clear(raw)
	var mail biz.MasterMail
	if err = json.Unmarshal(raw, &mail); err != nil {
		return false, nil
	}
	if mail.VerificationID == 0 {
		return false, nil
	}
	verification, err := c.EmailVerification.Get(ctx, mail.VerificationID)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return verification.Purpose == emailverification.PurposeRESET_PASSWORD, nil
}

func (r *SystemRepo) waitForLicense(ctx context.Context, tx *ent.Tx, meta *ent.SystemTask, now time.Time) error {
	if meta.LicenseWaitStartedAt != nil {
		return nil
	}
	return tx.SystemTask.UpdateOneID(meta.ID).SetLicenseWaitStartedAt(now).Exec(ctx)
}
func (r *SystemRepo) resumeAfterLicense(ctx context.Context, tx *ent.Tx, meta *ent.SystemTask, now time.Time) error {
	if meta.LicenseWaitStartedAt == nil {
		return nil
	}
	elapsed := now.Sub(*meta.LicenseWaitStartedAt)
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > time.Duration(math.MaxInt64-meta.LicenseWaitNanoseconds) {
		elapsed = time.Duration(math.MaxInt64 - meta.LicenseWaitNanoseconds)
	}
	meta.LicenseWaitNanoseconds += int64(elapsed)
	meta.LicenseWaitStartedAt = nil
	return tx.SystemTask.UpdateOneID(meta.ID).SetLicenseWaitNanoseconds(meta.LicenseWaitNanoseconds).ClearLicenseWaitStartedAt().Exec(ctx)
}
func taskRetryExpired(now time.Time, first *time.Time, meta *ent.SystemTask) bool {
	return biz.TaskDeadlineReached(now.Add(-time.Duration(meta.LicenseWaitNanoseconds)), first)
}
func (r *SystemRepo) taskWritable(ctx context.Context, c *ent.Client, row *ent.Outbox) (bool, bool, error) {
	if row.Type == biz.TelemetryTask || row.Type == biz.MonitorProjectionTask {
		return true, false, nil
	} // §14.2: metric/usage ingestion continues in read-only mode.
	recovery, err := r.taskRecovery(ctx, c, row)
	if err != nil {
		return false, false, err
	}
	if recovery || r.License == nil {
		return true, recovery, nil
	}
	err = r.License.CheckWriteClient(ctx, c)
	if biz.IsLicenseReadOnly(err) {
		return false, false, nil
	}
	return err == nil, false, err
}
