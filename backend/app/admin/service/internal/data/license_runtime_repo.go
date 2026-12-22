package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/licenseruntime"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/site"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	klog "github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"
	"slices"
	"time"
)

type LicenseRuntimeRepo struct {
	client  *ent.Client
	secrets biz.SecretStore
	Key     ed25519.PublicKey
	Machine func() (string, error)
	Now     func() time.Time
	Center  string
	driver  string
}

func NewLicenseRuntimeRepo(c *ent.Client, secrets biz.SecretStore, key ed25519.PublicKey, machine func() (string, error), driver, center string) *LicenseRuntimeRepo {
	return &LicenseRuntimeRepo{client: c, secrets: secrets, Key: key, Machine: machine, Now: func() time.Time { return time.Now().UTC() }, Center: center, driver: driver}
}
func (r *LicenseRuntimeRepo) Initialize(ctx context.Context) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	credential := make([]byte, licenseproto.CredentialBytes)
	if _, err := rand.Read(credential); err != nil {
		return err
	}
	defer clear(credential)
	deployment := uuid.NewString()
	sealed, err := r.secrets.Seal("master:license-instance:"+deployment, credential)
	if err != nil {
		return err
	}
	return r.client.LicenseRuntime.CreateBulk(r.client.LicenseRuntime.Create().SetID(1).SetDeploymentID(deployment).SetCredentialCiphertext(sealed)).OnConflictColumns(licenseruntime.FieldID).DoNothing().Exec(ctx)
}
func (r *LicenseRuntimeRepo) transaction(ctx context.Context, run func(context.Context, *ent.Tx) error) (err error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if err = run(ctx, tx); err != nil {
		return err
	}
	err = tx.Commit()
	committed = err == nil
	return err
}
func (r *LicenseRuntimeRepo) row(ctx context.Context, c *ent.Client, locked bool) (*ent.LicenseRuntime, error) {
	q := c.LicenseRuntime.Query().Where(licenseruntime.IDEQ(1))
	if locked && r.driver == "postgres" {
		q.ForUpdate()
	}
	return q.Only(appViewer.NewSystemViewerContext(ctx))
}
func (r *LicenseRuntimeRepo) Begin(ctx context.Context) (result biz.LicenseAttempt, err error) {
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := r.row(ctx, tx.Client(), true)
		if e != nil {
			return e
		}
		credential, e := r.secrets.Open("master:license-instance:"+row.DeploymentID, row.CredentialCiphertext)
		if e != nil {
			return e
		}
		result = biz.LicenseAttempt{Deployment: row.DeploymentID, Generation: row.BindingGeneration, Revision: row.Revision + 1, Credential: credential}
		return tx.LicenseRuntime.UpdateOneID(1).AddRevision(1).Exec(ctx)
	})
	if err != nil {
		clear(result.Credential)
		return result, err
	}
	result.Nodes, result.Sites = r.usage(ctx)
	return result, nil
}

// usage counts what the check reports: every node that is not deleted takes a
// seat (R-LIC-06), and so does every site not deleted. It runs outside the
// attempt transaction: a failed count must never stop a license renewal.
func (r *LicenseRuntimeRepo) usage(ctx context.Context) (nodes, sites uint64) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	count := func(what string, query func(context.Context) (int, error)) uint64 {
		n, err := query(ctx)
		if err != nil {
			klog.Warnf("license usage: count %s: %v", what, err)
			return 0
		}
		return uint64(n)
	}
	return count("nodes", r.client.Node.Query().Where(node.DeletedAtIsNil()).Count),
		count("sites", r.client.Site.Query().Where(site.DeletedAtIsNil()).Count)
}
func (r *LicenseRuntimeRepo) Accept(ctx context.Context, a biz.LicenseAttempt, action string, signed licenseproto.SignedGrant, contactErr error) error {
	var rejected error
	var denial string
	err := r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := r.row(ctx, tx.Client(), true)
		if err != nil {
			return err
		}
		if row.Revision != a.Revision || row.DeploymentID != a.Deployment {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		u := tx.LicenseRuntime.UpdateOneID(1).SetLastCheckedAt(r.Now()).SetLastError("")
		reason := ""
		accepted := false
		if contactErr == nil {
			g, e := licenseproto.VerifyGrant(signed, r.Key)
			machine, me := r.Machine()
			hash, he := licenseproto.HashMachineCode(machine)
			if e != nil {
				reason = "LICENSE_SIGNATURE_INVALID"
			} else if me != nil || he != nil || g.DeploymentID != row.DeploymentID || g.MachineCodeHash != hash {
				reason = "LICENSE_SUBJECT_MISMATCH"
			} else if action == "check" && (g.LicenseID != row.LicenseID || g.BindingGeneration < row.BindingGeneration) {
				reason = "BINDING_GENERATION_MISMATCH"
			} else {
				issued, _ := time.Parse(time.RFC3339, g.IssuedAt)
				// A new signed grant cannot precede the previously accepted issued_at.
				old, _, _ := r.evaluate(row, r.Now())
				if old != nil {
					oldIssued, _ := time.Parse(time.RFC3339, old.IssuedAt)
					if issued.Before(oldIssued) {
						reason = "LICENSE_STALE_GRANT"
					}
				}
				if reason == "" {
					raw, e := json.Marshal(signed)
					if e != nil {
						return e
					}
					u.SetSignedGrant(raw).SetBindingGeneration(g.BindingGeneration).SetLicenseID(g.LicenseID).SetBlockedReason("")
					// Online recovery resets a poisoned local high-water mark to signed server time.
					u.SetLastTrustedAt(issued)
					accepted = true
				}
			}
			if !accepted {
				denial = reason
				u.SetBlockedReason(reason).SetLastError(reason)
				rejected = &licenseclient.Failure{Reason: reason}
			}
		} else {
			reason = "LICENSE_LOCAL_UNAVAILABLE"
			var failure *licenseclient.Failure
			if errors.As(contactErr, &failure) {
				reason = failure.Reason
			}
			u.SetLastError(reason)
			denied := slices.Contains([]string{"SUSPENDED", "REVOKED", "IP_MISMATCH", "MACHINE_MISMATCH", "EXPIRED", "BINDING_GENERATION_MISMATCH", "BINDING_NOT_FOUND", "LICENSE_SIGNATURE_INVALID", "LICENSE_RESPONSE_INVALID"}, reason)
			if !licenseclient.IsOffline(contactErr) && (action == "check" || denied) {
				denial = reason
				u.SetBlockedReason(reason)
			}
		}
		if err = u.Exec(ctx); err != nil {
			return err
		}
		if err = tx.LicenseEvent.Create().SetAction(action).SetReason(reason).SetRuntimeRevision(a.Revision).SetAccepted(accepted).Exec(ctx); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		if denial != "" {
			// An event-store failure must never restore a revoked grant's write access. / R-LIC-04：拒绝状态失败关闭。
			latchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			err = errors.Join(err, r.latchDenial(latchCtx, a, denial))
		}
		return err
	}
	return rejected
}

// Keep the last trusted grant unchanged while independently preserving a definitive denial.
// The same fence prevents an old failed attempt from blocking a newer successful contact.
func (r *LicenseRuntimeRepo) latchDenial(ctx context.Context, a biz.LicenseAttempt, reason string) error {
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := r.row(ctx, tx.Client(), true)
		if err != nil {
			return err
		}
		if row.Revision != a.Revision || row.DeploymentID != a.Deployment {
			return nil
		}
		return tx.LicenseRuntime.UpdateOneID(1).SetBlockedReason(reason).SetLastError(reason).Exec(ctx)
	})
}
func (r *LicenseRuntimeRepo) evaluate(row *ent.LicenseRuntime, now time.Time) (*licenseproto.Grant, biz.LicenseMode, string) {
	s := biz.LicenseState{Blocked: row.BlockedReason}
	if row.LastTrustedAt != nil {
		s.LastTrusted = *row.LastTrustedAt
	}
	if len(row.SignedGrant) > 0 {
		signed, err := licenseproto.DecodeSignedGrant(row.SignedGrant)
		if err == nil {
			var g licenseproto.Grant
			g, err = licenseproto.VerifyGrant(signed, r.Key)
			if err == nil {
				s.Grant = &g
			}
		}
		if err != nil {
			s.Blocked = "LICENSE_SIGNATURE_INVALID"
		} else {
			machine, e := r.Machine()
			hash, he := licenseproto.HashMachineCode(machine)
			if e != nil || he != nil || s.Grant.DeploymentID != row.DeploymentID || s.Grant.MachineCodeHash != hash || s.Grant.LicenseID != row.LicenseID || s.Grant.BindingGeneration != row.BindingGeneration {
				s.Blocked = "LICENSE_SUBJECT_MISMATCH"
			}
		}
	}
	m := biz.EvaluateLicense(s, now)
	blocked := s.Blocked
	if m.Reason == "LICENSE_CLOCK_ROLLBACK" {
		blocked = m.Reason
	}
	return s.Grant, m, blocked
}
func (r *LicenseRuntimeRepo) state(ctx context.Context) (row *ent.LicenseRuntime, g *licenseproto.Grant, m biz.LicenseMode, err error) {
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		var e error
		row, e = r.row(ctx, tx.Client(), true)
		if e != nil {
			return e
		}
		var blocked string
		g, m, blocked = r.evaluate(row, r.Now())
		if row.LastTrustedAt == nil || m.EffectiveTime.After(*row.LastTrustedAt) || blocked != row.BlockedReason {
			return tx.LicenseRuntime.UpdateOneID(1).SetLastTrustedAt(m.EffectiveTime).SetBlockedReason(blocked).Exec(ctx)
		}
		return nil
	})
	return
}
func (r *LicenseRuntimeRepo) CheckWrite(ctx context.Context) error {
	_, _, m, err := r.state(ctx)
	if err != nil {
		return err
	}
	if !m.Writable() {
		return biz.LicenseDenied()
	}
	return nil
}

// CheckWritePreflight reads committed state for idempotent finance requests.
// The finance transaction still fences writes and replays with CheckWriteClient.
func (r *LicenseRuntimeRepo) CheckWritePreflight(ctx context.Context) error {
	row, err := r.row(ctx, r.client, false)
	if err != nil {
		return err
	}
	_, mode, _ := r.evaluate(row, r.Now())
	if !mode.Writable() {
		return r.CheckWrite(ctx)
	}
	return nil
}

// CheckWriteClient rechecks inside the caller's transaction; its row lock fences state changes. / R-LIC-05：事务内再次复核。
func (r *LicenseRuntimeRepo) CheckWriteClient(ctx context.Context, c *ent.Client) error {
	row, err := r.row(ctx, c, true)
	if err != nil {
		return err
	}
	_, m, blocked := r.evaluate(row, r.Now())
	if row.LastTrustedAt == nil || m.EffectiveTime.After(*row.LastTrustedAt) || blocked != row.BlockedReason {
		if err = c.LicenseRuntime.UpdateOneID(1).SetLastTrustedAt(m.EffectiveTime).SetBlockedReason(blocked).Exec(appViewer.NewSystemViewerContext(ctx)); err != nil {
			return err
		}
	}
	if !m.Writable() {
		return biz.LicenseDenied()
	}
	return nil
}
func (r *LicenseRuntimeRepo) Status(ctx context.Context) (*pb.MasterLicenseStatus, error) {
	row, g, m, err := r.state(ctx)
	if err != nil {
		return nil, err
	}
	mode := pb.LicenseRunMode(pb.LicenseRunMode_value["LICENSE_RUN_MODE_"+m.Mode])
	zone := "Asia/Shanghai"
	setting, zoneErr := r.client.CDNSetting.Query().Where(cdnsetting.SectionEQ("site"), cdnsetting.KeyEQ("default")).Only(ctx)
	if zoneErr != nil && !ent.IsNotFound(zoneErr) {
		return nil, zoneErr
	}
	if setting != nil {
		if value, ok := setting.ValueJSON["timeZone"].(string); ok && value != "" {
			zone = value
		}
	}
	if _, zoneErr = time.LoadLocation(zone); zoneErr != nil {
		return nil, zoneErr
	}
	status := &pb.MasterLicenseStatus{TimeZone: zone, Runtime: &pb.MasterLicenseMode{Mode: mode, Reason: m.Reason, Writable: m.Writable()}, DeploymentId: row.DeploymentID, LicenseId: row.LicenseID, BindingGeneration: row.BindingGeneration, LastError: row.LastError, CenterUrl: r.Center, VerificationKeyConfigured: len(r.Key) == ed25519.PublicKeySize}
	if row.LastCheckedAt != nil {
		status.LastCheckedAt = timestamppb.New(*row.LastCheckedAt)
	}
	if g != nil {
		status.CustomerName = g.CustomerName
		status.BoundIp = g.BoundIP
		status.NodeLimit = g.NodeLimit
		status.Features = g.Features
		status.GraceDays = g.GraceDays
		stamp := func(raw string) *timestamppb.Timestamp {
			t, _ := time.Parse(time.RFC3339, raw)
			return timestamppb.New(t)
		}
		status.ValidFrom = stamp(g.ValidFrom)
		status.ExpiresAt = stamp(g.ExpiresAt)
		status.OfflineLeaseUntil = stamp(g.OfflineLeaseUntil)
		status.IssuedAt = stamp(g.IssuedAt)
	}
	return status, nil
}
