package data

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/certificate"
	"cdn-go/app/admin/service/internal/data/ent/certificatematerial"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	appViewer "cdn-go/pkg/entgo/viewer"
)

const (
	// CertificateRenewWindow starts automatic renewal. / R-CERT-05
	CertificateRenewWindow = 30 * 24 * time.Hour
	// CertificateRenewBackoff pauses automatic renewal after a run that
	// failed or was rolled back, so a broken setup does not loop.
	CertificateRenewBackoff = 24 * time.Hour
	// CertificateCandidateWait bounds how long a CANDIDATE waits for every
	// node; nodes that never report count as failed.
	CertificateCandidateWait = 6 * time.Hour
	// certificateSweepInterval throttles the 2-second dispatch loop.
	certificateSweepInterval = time.Minute
)

// certificateSweepState throttles Sweep per process.
type certificateSweepState struct {
	mu   sync.Mutex
	last time.Time
}

// hasActiveMaterial tells a renewal from a first issuance.
func hasActiveMaterial(ctx context.Context, c *ent.Client, id uint64) (bool, error) {
	return c.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(id),
		certificatematerial.SlotEQ(certificatematerial.SlotACTIVE)).Exist(ctx)
}

// sealCandidate stores renewed material in the CANDIDATE slot. / R-CERT-05
func (r *CertificateRepo) sealCandidate(ctx context.Context, tx *ent.Tx, id uint64, up biz.UploadedCertificate) error {
	certCT, err := r.secrets().Seal(biz.CertificateMaterialAAD(id, "CANDIDATE", "cert"), []byte(up.CertificatePEM))
	if err != nil {
		return err
	}
	keyRaw := []byte(up.PrivateKeyPEM)
	keyCT, err := r.secrets().Seal(biz.CertificateMaterialAAD(id, "CANDIDATE", "key"), keyRaw)
	clear(keyRaw)
	if err != nil {
		return err
	}
	if _, err = tx.CertificateMaterial.Delete().Where(certificatematerial.CertificateIDEQ(id),
		certificatematerial.SlotEQ(certificatematerial.SlotCANDIDATE)).Exec(ctx); err != nil {
		return err
	}
	active, err := tx.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(id),
		certificatematerial.SlotEQ(certificatematerial.SlotACTIVE)).Only(ctx)
	if err != nil {
		return err
	}
	return tx.CertificateMaterial.Create().SetCertificateID(id).SetSlot(certificatematerial.SlotCANDIDATE).
		SetCertPemCiphertext(certCT).SetKeyPemCiphertext(keyCT).SetGeneration(active.Generation + 1).Exec(ctx)
}

func encodeCandidateTargets(targets map[uint64]uint64) map[string]uint64 {
	out := make(map[string]uint64, len(targets))
	for id, g := range targets {
		out[strconv.FormatUint(id, 10)] = g
	}
	return out
}

func decodeCandidateTargets(raw map[string]uint64) map[uint64]uint64 {
	out := make(map[uint64]uint64, len(raw))
	for k, g := range raw {
		if id, err := strconv.ParseUint(k, 10, 64); err == nil && biz.ValidNodeID(id) && g > 0 {
			out[id] = g
		}
	}
	return out
}

// storeRenewal keeps the still-valid ACTIVE serving and rolls the renewed
// material out as CANDIDATE to every node of every bound site. With no bound
// site there is nothing to roll out and it becomes ACTIVE directly.
// / R-CERT-01, R-CERT-05
func (a *CertificateACME) storeRenewal(ctx context.Context, tx *ent.Tx, current *ent.Certificate, up biz.UploadedCertificate, now time.Time) (bool, error) {
	bound, err := tx.Site.Query().Where(site.CertificateIDEQ(current.ID), site.DeletedAtIsNil()).Exist(ctx)
	if err != nil || !bound {
		return false, err
	}
	if err = a.Certs.sealCandidate(ctx, tx, current.ID, up); err != nil {
		return false, err
	}
	targets, err := a.Certs.republishSiteTargets(ctx, tx, current.ID, "CERTIFICATE_RENEWED", now)
	if err != nil {
		return false, err
	}
	err = tx.Certificate.UpdateOne(current).SetStatus(certificate.StatusVALID).SetLastError("").
		SetCandidateTargets(encodeCandidateTargets(targets)).SetCandidateSince(now).ClearRenewRetryAt().
		AddRevision(1).SetUpdatedAt(now).Exec(ctx)
	return true, err
}

// Sweep runs from the task dispatcher: it queues automatic renewals and
// settles CANDIDATE rollouts. It does real work at most once a minute.
func (a *CertificateACME) Sweep(ctx context.Context) error {
	now := a.now()
	a.sweep.mu.Lock()
	if !a.sweep.last.IsZero() && now.Sub(a.sweep.last) < certificateSweepInterval {
		a.sweep.mu.Unlock()
		return nil
	}
	a.sweep.last = now
	a.sweep.mu.Unlock()
	ctx = appViewer.NewSystemViewerContext(ctx)
	if err := a.settleCandidates(ctx, now); err != nil {
		return err
	}
	if err := a.queueRenewals(ctx, now); err != nil {
		return err
	}
	return a.notifyExpiring(ctx, now)
}

// queueRenewals starts issuance for auto-renewing ACME certificates within
// 30 days of expiry. / R-CERT-05
func (a *CertificateACME) queueRenewals(ctx context.Context, now time.Time) error {
	ids, err := a.client().Certificate.Query().Where(certificate.AutoRenew(true),
		certificate.TypeIn(certificate.TypeLETSENCRYPT, certificate.TypeZEROSSL),
		certificate.StatusEQ(certificate.StatusVALID), certificate.NotAfterNotNil(),
		certificate.NotAfterLTE(now.Add(CertificateRenewWindow)), certificate.CandidateSinceIsNil(),
		certificate.Or(certificate.RenewRetryAtIsNil(), certificate.RenewRetryAtLTE(now))).
		Order(ent.Asc(certificate.FieldNotAfter)).Limit(100).IDs(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		err = a.Certs.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			row, err := certificateRow(ctx, tx.Client(), id, 0, true)
			if err != nil {
				return err
			}
			if row.Status != certificate.StatusVALID || row.CandidateSince != nil || !row.AutoRenew {
				return nil
			}
			settings, err := a.Certs.readACMESettings(ctx, tx.Client())
			if err != nil {
				return err
			}
			if !settings.ready(row.Type) {
				return tx.Certificate.UpdateOne(row).SetRenewRetryAt(now.Add(CertificateRenewBackoff)).
					SetLastError(biz.ACMEErrorSummary(biz.ACMEError("ACME_NOT_CONFIGURED"))).Exec(ctx)
			}
			row, err = tx.Certificate.UpdateOne(row).SetStatus(certificate.StatusPENDING).SetLastError("").
				AddRevision(1).SetUpdatedAt(now).Save(ctx)
			if err != nil {
				return err
			}
			return a.Certs.enqueueCertificateIssueTx(ctx, tx, row, now)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// settleCandidates promotes a CANDIDATE once every target node applied it,
// and rolls back to ACTIVE when any node failed or the wait ran out.
// / R-CERT-05
func (a *CertificateACME) settleCandidates(ctx context.Context, now time.Time) error {
	rows, err := a.client().Certificate.Query().Where(certificate.CandidateSinceNotNil()).Limit(100).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		targets := decodeCandidateTargets(row.CandidateTargets)
		evidence := a.Evidence
		if evidence == nil {
			evidence = packageSwitchResults
		}
		results, err := evidence(ctx, a.client(), targets, now)
		if err != nil {
			return err
		}
		applied, failed := true, false
		for id := range targets {
			applied = applied && results[id].Applied
			failed = failed || results[id].Failed
		}
		switch {
		case applied:
			err = a.promoteCandidate(ctx, row.ID, now)
		case failed || now.Sub(*row.CandidateSince) >= CertificateCandidateWait:
			err = a.rollbackCandidate(ctx, row.ID, failedNodes(targets, results), now)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func failedNodes(targets map[uint64]uint64, evidence map[uint64]packageSwitchNodeEvidence) []uint64 {
	var out []uint64
	for _, id := range slices.Sorted(maps.Keys(targets)) {
		if !evidence[id].Applied {
			out = append(out, id)
		}
	}
	return out
}

// promoteCandidate makes the rolled-out CANDIDATE the ACTIVE material; the
// old ACTIVE stays as PREVIOUS.
func (a *CertificateACME) promoteCandidate(ctx context.Context, id uint64, now time.Time) error {
	return a.Certs.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := certificateRow(ctx, tx.Client(), id, 0, true)
		if err != nil || row.CandidateSince == nil {
			return err
		}
		m, err := tx.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(id),
			certificatematerial.SlotEQ(certificatematerial.SlotCANDIDATE)).Only(ctx)
		if err != nil {
			return err
		}
		certPEM, keyPEM, err := a.Certs.openMaterial(id, m)
		if err != nil {
			return err
		}
		up, err := biz.VerifyUploadedCertificate(certPEM, keyPEM, now, a.Certs.Roots)
		if err != nil {
			return err
		}
		if err = tx.CertificateMaterial.DeleteOne(m).Exec(ctx); err != nil {
			return err
		}
		if err = a.Certs.sealActive(ctx, tx, id, up); err != nil {
			return err
		}
		// Snapshots already carry this material; no new publication is needed.
		return tx.Certificate.UpdateOne(row).SetNotBefore(up.NotBefore).SetNotAfter(up.NotAfter).
			SetIssuer(up.Issuer).SetFingerprint(up.Fingerprint).ClearCandidateTargets().ClearCandidateSince().
			ClearExpiryNotifiedFor().AddRevision(1).SetUpdatedAt(now).Exec(ctx)
	})
}

// rollbackCandidate drops the CANDIDATE and republishes ACTIVE everywhere.
func (a *CertificateACME) rollbackCandidate(ctx context.Context, id uint64, nodes []uint64, now time.Time) error {
	return a.Certs.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := certificateRow(ctx, tx.Client(), id, 0, true)
		if err != nil || row.CandidateSince == nil {
			return err
		}
		if _, err = tx.CertificateMaterial.Delete().Where(certificatematerial.CertificateIDEQ(id),
			certificatematerial.SlotEQ(certificatematerial.SlotCANDIDATE)).Exec(ctx); err != nil {
			return err
		}
		if _, err = a.Certs.republishSiteTargets(ctx, tx, id, "CERTIFICATE_ROLLED_BACK", now); err != nil {
			return err
		}
		summary := "CANDIDATE_ROLLED_BACK"
		if len(nodes) > 0 {
			summary += ": nodes " + joinUint64(nodes)
		}
		return tx.Certificate.UpdateOne(row).ClearCandidateTargets().ClearCandidateSince().
			SetRenewRetryAt(now.Add(CertificateRenewBackoff)).SetLastError(truncateError(summary)).
			AddRevision(1).SetUpdatedAt(now).Exec(ctx)
	})
}

func joinUint64(ids []uint64) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ","
		}
		out += strconv.FormatUint(id, 10)
	}
	return out
}

func truncateError(s string) string {
	if len(s) > 512 {
		return s[:512]
	}
	return s
}

// CertificateExpiryNotice is when the CERT_EXPIRY notice goes out. / R-CERT-06
const CertificateExpiryNotice = 7 * 24 * time.Hour

// notifyExpiring queues one CERT_EXPIRY email per certificate expiry date,
// subject to the user's subscription. / R-CERT-06
func (a *CertificateACME) notifyExpiring(ctx context.Context, now time.Time) error {
	rows, err := a.client().Certificate.Query().Where(certificate.NotAfterNotNil(), certificate.NotAfterGT(now),
		certificate.NotAfterLTE(now.Add(CertificateExpiryNotice))).Limit(200).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.ExpiryNotifiedFor != nil && row.ExpiryNotifiedFor.Equal(*row.NotAfter) {
			continue
		}
		notAfter := *row.NotAfter
		err = a.Certs.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			_, err := a.System.RecordNotificationTx(ctx, tx, biz.NotificationSnapshot{
				EventKey:    "cert-expiry:" + strconv.FormatUint(row.ID, 10) + ":" + strconv.FormatInt(notAfter.Unix(), 10),
				UserID:      row.UserID,
				MessageType: "CERT_EXPIRY",
				Channel:     "EMAIL",
				Title:       "证书即将到期：" + row.Name,
				Content: "证书 " + row.Name + "（" + strings.Join(row.Domains, ", ") + "）将于 " +
					notAfter.UTC().Format("2006-01-02 15:04 UTC") + " 到期，请及时续期或更换。",
			})
			if err != nil {
				return err
			}
			return tx.Certificate.UpdateOneID(row.ID).SetExpiryNotifiedFor(notAfter).Exec(ctx)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// checkCertificateLimitTx enforces the packages' cert_limit on a new
// certificate. The owner's customer profile row serializes concurrent
// creations. / R-CERT-07
func checkCertificateLimitTx(ctx context.Context, tx *ent.Tx, owner uint64, now time.Time) error {
	if _, err := tx.CustomerProfile.Query().Where(customerprofile.UserIDEQ(owner)).ForUpdate().Only(ctx); err != nil {
		return err
	}
	pkgs, err := tx.UserPackage.Query().Where(userpackage.UserIDEQ(owner), userpackage.StatusEQ(userpackage.StatusACTIVE)).All(ctx)
	if err != nil {
		return err
	}
	var limits []uint32
	for _, p := range pkgs {
		if !packageTermContains(p, now) {
			continue
		}
		snapshot, err := soldPackageBaseSnapshot(p)
		if err != nil {
			return err
		}
		limits = append(limits, snapshot.CertLimit)
	}
	limit, limited := biz.CertificateLimit(limits)
	if !limited {
		return nil
	}
	used, err := tx.Certificate.Query().Where(certificate.UserIDEQ(owner)).Count(ctx)
	if err != nil {
		return err
	}
	if uint64(used) >= uint64(limit) {
		return biz.CertificateError("LIMIT_EXCEEDED")
	}
	return nil
}
