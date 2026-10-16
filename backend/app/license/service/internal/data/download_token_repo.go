package data

import (
	"context"
	"time"

	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/activationcode"
	"cdn-go/app/license/service/internal/data/ent/binding"
	"cdn-go/app/license/service/internal/data/ent/downloadtoken"
	"cdn-go/app/license/service/internal/data/ent/license"
)

func downloadLicense(l *ent.License) *biz.LicenseState {
	return &biz.LicenseState{ID: l.ID, Status: string(l.Status), ValidFrom: l.ValidFrom, ExpiresAt: l.ExpiresAt, GraceDays: l.GraceDays, Generation: l.BindingGeneration}
}
func downloadCode(a *ent.ActivationCode) *biz.ActivationState {
	return &biz.ActivationState{ID: a.ID, LicenseID: a.LicenseID, Generation: a.Generation, Purpose: string(a.Purpose), ExpiresAt: a.ExpiresAt, Consumed: a.ConsumedAt != nil, Revoked: a.RevokedAt != nil}
}
func (r *ReleaseRepo) IssueToken(ctx context.Context, hash, tokenHash string, id uint64, now time.Time, ttl time.Duration) (expires time.Time, err error) {
	err = NewAdminRepo(r.data).transaction(ctx, func(tx *ent.Tx) error {
		a, err := tx.ActivationCode.Query().Where(activationcode.CodeHashEQ(hash)).Only(ctx)
		if ent.IsNotFound(err) {
			return biz.ClientError("ACTIVATION_CODE_INVALID")
		}
		if err != nil {
			return err
		}
		// Same license → code lock order as activation/rotation, no deadlock or stale admission.
		l, err := tx.License.Query().Where(license.IDEQ(a.LicenseID)).ForShare().Only(ctx)
		if err != nil {
			return err
		}
		a, err = tx.ActivationCode.Query().Where(activationcode.IDEQ(a.ID)).ForShare().Only(ctx)
		if err != nil {
			return err
		}
		bound, err := tx.Binding.Query().Where(binding.LicenseIDEQ(l.ID), binding.ReleasedAtIsNil()).Exist(ctx)
		if err != nil {
			return err
		}
		if !biz.ValidDownloadCode(downloadLicense(l), downloadCode(a), bound, now) {
			return biz.ClientError("ACTIVATION_CODE_INVALID")
		}
		expires = now.Add(ttl)
		if a.ExpiresAt.Before(expires) {
			expires = a.ExpiresAt
		}
		return tx.DownloadToken.Create().SetActivationCodeID(a.ID).SetReleaseID(id).SetTokenHash(tokenHash).SetExpiresAt(expires).Exec(ctx)
	})
	return expires, err
}
func (r *ReleaseRepo) AuthorizeToken(ctx context.Context, hash string, id uint64, now time.Time) error {
	// Candidate lookup only; the transaction below decides admission under the shared license lock.
	t, err := r.data.Client.DownloadToken.Query().Where(downloadtoken.TokenHashEQ(hash), downloadtoken.ReleaseIDEQ(id), downloadtoken.ExpiresAtGT(now), downloadtoken.RevokedAtIsNil(), downloadtoken.HasActivationCodeWith(activationcode.ConsumedAtIsNil(), activationcode.RevokedAtIsNil(), activationcode.ExpiresAtGT(now))).WithActivationCode(func(q *ent.ActivationCodeQuery) { q.WithLicense() }).Only(ctx)
	if ent.IsNotFound(err) {
		return biz.AdminError("FORBIDDEN")
	}
	if err != nil {
		return err
	}
	// Ent eager loading performs additional reads; recheck all mutable fields under the shared license lock.
	return NewAdminRepo(r.data).transaction(ctx, func(tx *ent.Tx) error {
		l, err := tx.License.Query().Where(license.IDEQ(t.Edges.ActivationCode.LicenseID)).ForShare().Only(ctx)
		if err != nil {
			return err
		}
		a, err := tx.ActivationCode.Query().Where(activationcode.IDEQ(t.ActivationCodeID)).ForShare().Only(ctx)
		if err != nil {
			return err
		}
		current, err := tx.DownloadToken.Get(ctx, t.ID)
		if err != nil {
			return err
		}
		if current.RevokedAt != nil || !now.Before(current.ExpiresAt) {
			return biz.AdminError("FORBIDDEN")
		}
		bound, err := tx.Binding.Query().Where(binding.LicenseIDEQ(l.ID), binding.ReleasedAtIsNil()).Exist(ctx)
		if err != nil {
			return err
		}
		if !biz.ValidDownloadCode(downloadLicense(l), downloadCode(a), bound, now) {
			return biz.AdminError("FORBIDDEN")
		}
		return nil
	})
}
func (r *ReleaseRepo) AuthorizeIP(ctx context.Context, ip string, now time.Time) error {
	// U-018: old bound_ip is eligible only while pending_ip is absent. No binding mutation here.
	rows, err := r.data.Client.Binding.Query().Where(binding.ReleasedAtIsNil(), binding.Or(binding.PendingIPEQ(ip), binding.And(binding.PendingIPIsNil(), binding.BoundIPEQ(ip)))).All(ctx)
	if err != nil {
		return err
	}
	for _, b := range rows {
		var allowed bool
		err = NewAdminRepo(r.data).transaction(ctx, func(tx *ent.Tx) error {
			l, err := tx.License.Query().Where(license.IDEQ(b.LicenseID)).ForShare().Only(ctx)
			if err != nil {
				return err
			}
			current, err := tx.Binding.Query().Where(binding.IDEQ(b.ID)).ForShare().Only(ctx)
			if err != nil {
				return err
			}
			state := &biz.BindingState{IP: current.BoundIP}
			if current.PendingIP != nil {
				state.PendingIP = *current.PendingIP
			}
			allowed = current.ReleasedAt == nil && biz.DownloadIP(state) == ip && l.ValidFrom != nil && l.ExpiresAt != nil && current.Generation == l.BindingGeneration && biz.ValidDownloadLicense(downloadLicense(l), now)
			return nil
		})
		if err != nil {
			return err
		}
		if allowed {
			return nil
		}
	}
	return biz.AdminError("FORBIDDEN")
}
