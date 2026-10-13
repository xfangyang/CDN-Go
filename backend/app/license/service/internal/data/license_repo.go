package data

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/activationcode"
	"cdn-go/app/license/service/internal/data/ent/binding"
	"cdn-go/app/license/service/internal/data/ent/license"
)

type ClientRepo struct{ data *Data }

func NewClientRepo(d *Data) *ClientRepo        { return &ClientRepo{data: d} }
func (r *ClientRepo) Secrets() biz.SecretStore { return r.data.secrets }
func (r *ClientRepo) ActivationLicense(ctx context.Context, hash string) (uint64, error) {
	a, err := r.data.Client.ActivationCode.Query().Where(activationcode.CodeHashEQ(hash)).Only(ctx)
	if ent.IsNotFound(err) {
		return 0, biz.ClientError("ACTIVATION_CODE_INVALID")
	}
	if err != nil {
		return 0, err
	}
	return a.LicenseID, nil
}
func (r *ClientRepo) FindBinding(ctx context.Context, deployment string) (*biz.BindingState, error) {
	return findBinding(ctx, r.data.Client, deployment, false)
}
func findBinding(ctx context.Context, c *ent.Client, deployment string, lock bool) (*biz.BindingState, error) {
	q := c.Binding.Query().Where(binding.DeploymentIDEQ(deployment), binding.ReleasedAtIsNil())
	if lock {
		q.ForUpdate()
	}
	b, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := &biz.BindingState{ID: b.ID, LicenseID: b.LicenseID, Generation: b.Generation, Deployment: b.DeploymentID, IP: b.BoundIP, CredentialHash: b.CredentialHash}
	if b.PendingIP != nil {
		s.PendingIP = *b.PendingIP
	}
	if b.MachineCodeHash != nil {
		s.MachineHash = *b.MachineCodeHash
	}
	if b.CredentialCiphertext != nil {
		s.Ciphertext = *b.CredentialCiphertext
	}
	return s, nil
}
func (r *ClientRepo) Transaction(ctx context.Context, id uint64, work func(biz.ClientTx) error) (err error) {
	tx, err := r.data.Client.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	l, err := tx.License.Query().Where(license.IDEQ(id)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return biz.ClientError("BINDING_NOT_FOUND")
	}
	if err != nil {
		return err
	}
	customer, err := tx.Customer.Get(ctx, l.CustomerID)
	if err != nil {
		return err
	}
	state := &biz.LicenseState{ID: l.ID, CustomerName: customer.Name, Status: string(l.Status), DurationDays: l.DurationDays, NodeLimit: l.NodeLimit, GraceDays: l.GraceDays, LeaseHours: l.OfflineLeaseHours, Features: l.Features, ValidFrom: l.ValidFrom, ExpiresAt: l.ExpiresAt, Generation: l.BindingGeneration}
	repo := &clientTx{tx: tx, l: state, secrets: r.data.secrets}
	if err = work(repo); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	err = tx.Commit()
	done = err == nil
	return err
}

type clientTx struct {
	tx      *ent.Tx
	l       *biz.LicenseState
	secrets *SecretStore
}

func (r *clientTx) License() *biz.LicenseState { return r.l }
func (r *clientTx) Binding(ctx context.Context, dep string) (*biz.BindingState, error) {
	return findBinding(ctx, r.tx.Client(), dep, true)
}
func (r *clientTx) Code(ctx context.Context, hash string) (*biz.ActivationState, error) {
	a, err := r.tx.ActivationCode.Query().Where(activationcode.CodeHashEQ(hash), activationcode.LicenseIDEQ(r.l.ID)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.ClientError("ACTIVATION_CODE_INVALID")
	}
	if err != nil {
		return nil, err
	}
	s := &biz.ActivationState{ID: a.ID, LicenseID: a.LicenseID, Generation: a.Generation, Purpose: string(a.Purpose), ExpiresAt: a.ExpiresAt, Consumed: a.ConsumedAt != nil, Revoked: a.RevokedAt != nil, Result: a.ActivationResult}
	if a.BindingID != nil {
		s.BindingID = *a.BindingID
	}
	if a.ActivationRequestHash != nil {
		s.RequestHash = *a.ActivationRequestHash
	}
	return s, nil
}
func (r *clientTx) SaveLicense(ctx context.Context, l *biz.LicenseState) error {
	return r.tx.License.UpdateOneID(l.ID).SetBindingGeneration(l.Generation).SetNillableValidFrom(l.ValidFrom).SetNillableExpiresAt(l.ExpiresAt).SetNillableFirstActivatedAt(l.ValidFrom).Exec(ctx)
}
func (r *clientTx) CreateBinding(ctx context.Context, b *biz.BindingState, key []byte) (err error) {
	rows, err := r.tx.QueryContext(ctx, "SELECT nextval(pg_get_serial_sequence('lic_bindings','id'))")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return err
		}
		return biz.ClientError("UNAVAILABLE")
	}
	if err = rows.Scan(&b.ID); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	sealed, err := r.secrets.Encrypt(biz.SecretRef{Purpose: biz.InstanceCredential, ID: b.ID}, key)
	if err != nil {
		return err
	}
	_, err = r.tx.Binding.Create().SetID(b.ID).SetLicenseID(b.LicenseID).SetGeneration(b.Generation).SetDeploymentID(b.Deployment).SetBoundIP(b.IP).SetMachineCodeHash(b.MachineHash).SetCredentialHash(b.CredentialHash).SetCredentialCiphertext(sealed).Save(ctx)
	if ent.IsConstraintError(err) {
		return biz.ClientError("BINDING_CONFLICT")
	}
	return err
}
func (r *clientTx) SaveBinding(ctx context.Context, b *biz.BindingState, now time.Time) error {
	u := r.tx.Binding.UpdateOneID(b.ID).SetBoundIP(b.IP).SetMachineCodeHash(b.MachineHash).SetLastCheckedAt(now)
	if b.PendingIP == "" {
		u.ClearPendingIP()
	} else {
		u.SetPendingIP(b.PendingIP)
	}
	return u.Exec(ctx)
}
func (r *clientTx) ConsumeCode(ctx context.Context, a *biz.ActivationState, now time.Time) error {
	return r.tx.ActivationCode.UpdateOneID(a.ID).SetConsumedAt(now).SetBindingID(a.BindingID).SetActivationRequestHash(a.RequestHash).SetActivationResult(a.Result).Exec(ctx)
}
func (r *clientTx) RecordCheck(ctx context.Context, e biz.CheckEvent) error {
	return r.tx.CheckEvent.Create().SetLicenseID(e.LicenseID).SetBindingID(e.BindingID).SetSourceIP(e.SourceIP).SetMasterVersion(e.Version).SetNodeCount(e.NodeCount).SetSiteCount(e.SiteCount).SetResult(e.Result).Exec(ctx)
}
