//go:build integration

package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"
	"context"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestM206PostgresTransactionFenceAndRollback_R_LIC_05(t *testing.T) {
	c := m202Repository(t, idempotencyPostgres(t), "postgres")
	r, key := m206Runtime(t, c)
	m206Activate(t, r, key)
	r.InstallWriteGuard()
	ctx := t.Context()
	// A business transaction owns the runtime fence until commit; a revocation cannot overtake its writes.
	tx, err := r.client.Tx(ctx)
	require.NoError(t, err)
	require.NoError(t, r.CheckWriteClient(ctx, tx.Client()))
	a := biz.LicenseAttempt{}
	result := make(chan error, 1)
	started := make(chan struct{})
	go func() { close(started); var e error; a, e = r.Begin(ctx); result <- e }()
	<-started
	select {
	case e := <-result:
		t.Fatalf("check crossed the transaction fence: %v", e)
	case <-time.After(150 * time.Millisecond):
	}
	require.NoError(t, tx.UserGroup.Create().SetName("TEST ONLY transaction before revoke").Exec(ctx))
	require.NoError(t, tx.Commit())
	require.NoError(t, <-result)
	require.NoError(t, r.Accept(ctx, a, "check", licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "SUSPENDED"}))
	clear(a.Credential)
	require.True(t, biz.IsLicenseReadOnly(c.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		return tx.UserGroup.Create().SetName("TEST ONLY denied after revoke").Exec(ctx)
	})))
	// R-LIC-04: event failure preserves the trusted grant but cannot undo an explicit denial.
	m206Activate(t, r, key)
	a, err = r.Begin(ctx)
	require.NoError(t, err)
	before, err := r.client.LicenseRuntime.Get(ctx, 1)
	require.NoError(t, err)
	_, err = r.client.ExecContext(ctx, `CREATE FUNCTION test_only_m206_fail_event() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'TEST ONLY event failure'; END $$`)
	require.NoError(t, err)
	_, err = r.client.ExecContext(ctx, `CREATE TRIGGER test_only_m206_fail BEFORE INSERT ON cdn_license_event FOR EACH ROW EXECUTE FUNCTION test_only_m206_fail_event()`)
	require.NoError(t, err)
	require.Error(t, r.Accept(ctx, a, "check", licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "REVOKED"}))
	clear(a.Credential)
	after, err := r.client.LicenseRuntime.Get(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "REVOKED", after.BlockedReason)
	require.Equal(t, before.SignedGrant, after.SignedGrant)
	restarted := NewLicenseRuntimeRepo(r.client, r.secrets, r.Key, r.Machine, r.driver, r.Center)
	restarted.Now = r.Now
	require.True(t, biz.IsLicenseReadOnly(restarted.CheckWrite(ctx)), "another process also observes the durable denial")
	// A grant whose event failed cannot clear that denial or replace the previous grant.
	freshTime := r.Now().Add(time.Minute)
	r.Now = func() time.Time { return freshTime }
	restarted.Now = r.Now
	a, err = r.Begin(ctx)
	require.NoError(t, err)
	require.Error(t, r.Accept(ctx, a, "check", m206Signed(t, r, key, a), nil))
	clear(a.Credential)
	after, err = r.client.LicenseRuntime.Get(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "REVOKED", after.BlockedReason)
	require.Equal(t, before.SignedGrant, after.SignedGrant)
	_, err = r.client.ExecContext(ctx, `DROP TRIGGER test_only_m206_fail ON cdn_license_event`)
	require.NoError(t, err)
	m206Activate(t, r, key)
	require.NoError(t, restarted.CheckWrite(ctx))
}
