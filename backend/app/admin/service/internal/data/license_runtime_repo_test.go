package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	clientpb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/emailverification"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/routepolicy"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func m206Runtime(t *testing.T, c *CustomerRepo) (*LicenseRuntimeRepo, ed25519.PrivateKey) {
	t.Helper()
	key, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	r := NewLicenseRuntimeRepo(c.client, c.secrets, key, func() (string, error) { return strings.Repeat("a", 64), nil }, c.driver, "https://test-only.invalid")
	r.Now = c.Now
	require.NoError(t, r.Initialize(t.Context()))
	c.License = r
	return r, private
}

func TestM206ReadOnlyWaitingDoesNotConsumeRetryWindow_U022(t *testing.T) {
	c := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r, key := m206Runtime(t, c)
	m206Activate(t, r, key)
	r.InstallWriteGuard()
	system := NewSystemRepo(c)
	ctx := t.Context()
	now := r.Now()
	first := now
	c.Now = func() time.Time { return now }
	r.Now = c.Now
	id := m205Task(t, system, "test-only-paused-failure-window", biz.TaskOptions{})
	job, err := system.ClaimTask(ctx, now, nil)
	require.NoError(t, err)
	require.NoError(t, system.FinishTask(ctx, job, now, fmt.Errorf("TEST ONLY transient"), ""))
	now = now.Add(2 * time.Minute)
	a, err := r.Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, r.Accept(ctx, a, "check", licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "SUSPENDED"}))
	clear(a.Credential)
	job, err = system.ClaimTask(ctx, now, nil)
	require.NoError(t, err)
	require.Nil(t, job)
	now = now.Add(48 * time.Hour)
	m206Activate(t, r, key)
	job, err = system.ClaimTask(ctx, now, nil)
	require.NoError(t, err)
	require.NotNil(t, job)
	meta, err := r.client.SystemTask.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, int64(48*time.Hour), meta.LicenseWaitNanoseconds)
	require.Nil(t, meta.LicenseWaitStartedAt)
	row, err := r.client.Outbox.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, first, *row.FirstFailedAt)
	require.Equal(t, int32(2), row.Attempts)
	require.False(t, taskRetryExpired(first.Add(48*time.Hour+24*time.Hour-time.Nanosecond), row.FirstFailedAt, meta))
	require.True(t, taskRetryExpired(first.Add(48*time.Hour+24*time.Hour), row.FirstFailedAt, meta))
}

func TestM206WaitBeforeFirstFailureDoesNotExtendWindow_U022(t *testing.T) {
	c := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r, key := m206Runtime(t, c)
	system := NewSystemRepo(c)
	now := r.Now()
	c.Now = func() time.Time { return now }
	r.Now = c.Now
	id := m205Task(t, system, "test-only-wait-before-first-failure", biz.TaskOptions{})
	r.InstallWriteGuard()
	job, err := system.ClaimTask(t.Context(), now, nil)
	require.NoError(t, err)
	require.Nil(t, job)
	now = now.Add(48 * time.Hour)
	m206Activate(t, r, key)
	job, err = system.ClaimTask(t.Context(), now, nil)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, system.FinishTask(t.Context(), job, now, fmt.Errorf("TEST ONLY first failure"), ""))
	meta, err := c.client.SystemTask.Get(t.Context(), id)
	require.NoError(t, err)
	require.Zero(t, meta.LicenseWaitNanoseconds, "waiting before the first failure is outside its new retry window")
	row, err := c.client.Outbox.Get(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, now, *row.FirstFailedAt)
	require.False(t, taskRetryExpired(now.Add(24*time.Hour-time.Nanosecond), row.FirstFailedAt, meta))
	require.True(t, taskRetryExpired(now.Add(24*time.Hour), row.FirstFailedAt, meta))
}

// R-LIC-05 / U-022: only password recovery mail may execute while read-only, including malformed-intent rejection.
func TestM206RecoveryMailExemption_R_LIC_05(t *testing.T) {
	c := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r, key := m206Runtime(t, c)
	ctx := t.Context()
	now := r.Now()
	system := NewSystemRepo(c)
	var resetID, malformedID uint64
	for _, purpose := range []emailverification.Purpose{emailverification.PurposeREGISTER, emailverification.PurposeBIND_EMAIL, emailverification.PurposeRESET_PASSWORD} {
		v, err := c.client.EmailVerification.Create().SetPortal("user").SetEmail("test-only@example.invalid").SetPurpose(purpose).SetCodeHash("TEST ONLY unused hash").SetSentAt(now).SetExpiresAt(now.Add(10 * time.Minute)).Save(ctx)
		require.NoError(t, err)
		id := m205Task(t, system, "test-only-recovery-"+string(purpose), biz.TaskOptions{})
		row, err := c.client.Outbox.Get(ctx, id)
		require.NoError(t, err)
		raw, err := json.Marshal(biz.MasterMail{VerificationID: v.ID})
		require.NoError(t, err)
		sealed, err := c.secrets.Seal("master:mail-outbox:"+row.EventKey, raw)
		require.NoError(t, err)
		require.NoError(t, c.client.Outbox.UpdateOneID(id).SetPayloadCiphertext(sealed).Exec(ctx))
		if purpose == emailverification.PurposeRESET_PASSWORD {
			resetID = id
		}
	}
	_ = m205Task(t, system, "test-only-smtp-not-recovery", biz.TaskOptions{})
	malformedID = m205Task(t, system, "test-only-malformed-mail", biz.TaskOptions{})
	require.NoError(t, c.client.Outbox.UpdateOneID(malformedID).SetPayloadCiphertext("TEST ONLY invalid ciphertext").Exec(ctx))
	r.InstallWriteGuard()
	job, err := system.ClaimTask(ctx, now, []string{"MAIL"})
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, resetID, job.ID)
	require.True(t, job.Recovery)
	_, err = system.CheckpointTask(ctx, job, now)
	require.NoError(t, err)
	require.NoError(t, system.FinishTask(ctx, job, now, nil, ""))
	job, err = system.ClaimTask(ctx, now, []string{"MAIL"})
	require.NoError(t, err)
	require.Nil(t, job)
	rows, err := c.client.Outbox.Query().Where(outbox.StatusEQ(outbox.StatusPENDING)).All(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	for _, row := range rows {
		require.Zero(t, row.Attempts)
		require.Equal(t, "LICENSE_READ_ONLY", row.LastError)
	}
	m206Activate(t, r, key)
	// A corrupt body must not prevent scanning/claiming every later task once writes are allowed.
	for range 4 {
		job, err = system.ClaimTask(ctx, now, []string{"MAIL"})
		require.NoError(t, err)
		require.NotNil(t, job)
		if job.ID == malformedID {
			require.False(t, job.Recovery)
			require.NoError(t, system.FinishTask(ctx, job, now, fmt.Errorf("TEST ONLY corrupt intent"), ""))
		} else {
			require.NoError(t, system.FinishTask(ctx, job, now, nil, ""))
		}
	}
	malformed, err := c.client.SystemTask.Get(ctx, malformedID)
	require.NoError(t, err)
	require.Equal(t, int32(1), malformed.Failures)
}

type m206Remote struct {
	activate func(context.Context, *clientpb.ActivateRequest) (licenseproto.SignedGrant, error)
}

func (m m206Remote) Activate(ctx context.Context, r *clientpb.ActivateRequest) (licenseproto.SignedGrant, error) {
	return m.activate(ctx, r)
}
func (m m206Remote) Check(context.Context, string, []byte, *clientpb.CheckRequest) (licenseproto.SignedGrant, error) {
	return licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "LICENSE_NETWORK_UNAVAILABLE", Offline: true}
}
func TestM206CancelledCallerPersistsWithoutLocking_R_LIC_03(t *testing.T) {
	c := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r, key := m206Runtime(t, c)
	ctx, cancel := context.WithCancel(t.Context())
	u := biz.LicenseUsecase{Repository: r, Machine: r.Machine, Version: "TEST ONLY", Remote: m206Remote{activate: func(context.Context, *clientpb.ActivateRequest) (licenseproto.SignedGrant, error) {
		cancel()
		return licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "LICENSE_NETWORK_UNAVAILABLE", Offline: true, Cause: context.Canceled}
	}}}
	_, err := u.Contact(ctx, "TEST ONLY fake code", true)
	require.ErrorIs(t, err, context.Canceled)
	status, err := r.Status(t.Context())
	require.NoError(t, err)
	require.Equal(t, "LICENSE_NETWORK_UNAVAILABLE", status.LastError)
	require.Equal(t, pb.LicenseRunMode_LICENSE_RUN_MODE_UNACTIVATED, status.Runtime.Mode)
	u.Remote = m206Remote{activate: func(_ context.Context, req *clientpb.ActivateRequest) (licenseproto.SignedGrant, error) {
		return m206Signed(t, r, key, biz.LicenseAttempt{Deployment: req.DeploymentId}), nil
	}}
	status, err = u.Contact(t.Context(), "TEST ONLY fake code", true)
	require.NoError(t, err)
	require.True(t, status.Runtime.Writable)
}
func m206Signed(t *testing.T, r *LicenseRuntimeRepo, private ed25519.PrivateKey, a biz.LicenseAttempt) licenseproto.SignedGrant {
	t.Helper()
	now := r.Now().Truncate(time.Second)
	hash, err := licenseproto.HashMachineCode(strings.Repeat("a", 64))
	require.NoError(t, err)
	g := licenseproto.Grant{Schema: "v1", LicenseID: 1, CustomerName: "TEST ONLY", DeploymentID: a.Deployment, BoundIP: "192.0.2.1", MachineCodeHash: hash, NodeLimit: 2, Features: []string{}, ValidFrom: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), GraceDays: 7, OfflineLeaseUntil: now.Add(72 * time.Hour).Format(time.RFC3339), IssuedAt: now.Format(time.RFC3339), BindingGeneration: 2}
	signed, err := licenseproto.SignGrant(g, private)
	require.NoError(t, err)
	return signed
}
func m206Activate(t *testing.T, r *LicenseRuntimeRepo, private ed25519.PrivateKey) {
	t.Helper()
	a, err := r.Begin(t.Context())
	require.NoError(t, err)
	defer clear(a.Credential)
	require.NoError(t, r.Accept(t.Context(), a, "activate", m206Signed(t, r, private, a), nil))
}
func TestM206PersistenceDenialAndRecovery_R_LIC_01_04(t *testing.T) {
	c := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r, key := m206Runtime(t, c)
	ctx := t.Context()
	initial, err := r.Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, r.Initialize(ctx))
	again, err := r.Begin(ctx)
	require.NoError(t, err)
	require.Equal(t, initial.Deployment, again.Deployment)
	require.Equal(t, initial.Credential, again.Credential)
	clear(initial.Credential)
	clear(again.Credential)
	status, err := r.Status(ctx)
	require.NoError(t, err)
	require.Equal(t, pb.LicenseRunMode_LICENSE_RUN_MODE_UNACTIVATED, status.Runtime.Mode)
	require.True(t, biz.IsLicenseReadOnly(r.CheckWrite(ctx)))
	m206Activate(t, r, key)
	require.NoError(t, r.CheckWrite(ctx))
	status, err = r.Status(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(2), status.BindingGeneration)
	require.NotNil(t, status.ExpiresAt)
	require.Empty(t, status.LastError)
	for _, test := range []struct{ action, reason string }{
		{"check", "SUSPENDED"}, {"check", "REVOKED"}, {"check", "IP_MISMATCH"}, {"check", "MACHINE_MISMATCH"}, {"check", "EXPIRED"},
		{"activate", "SUSPENDED"}, {"activate", "REVOKED"}, {"activate", "IP_MISMATCH"}, {"activate", "MACHINE_MISMATCH"}, {"activate", "EXPIRED"},
	} {
		reason := test.reason
		a, err := r.Begin(ctx)
		require.NoError(t, err)
		require.NoError(t, r.Accept(ctx, a, test.action, licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: reason}))
		clear(a.Credential)
		require.True(t, biz.IsLicenseReadOnly(r.CheckWrite(ctx)))
		status, err = r.Status(ctx)
		require.NoError(t, err)
		require.Equal(t, reason, status.Runtime.Reason)
		// Offline errors do not remove a previous denial or extend the trusted grant.
		a, err = r.Begin(ctx)
		require.NoError(t, err)
		lease := status.OfflineLeaseUntil
		require.NoError(t, r.Accept(ctx, a, "check", licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "LICENSE_NETWORK_UNAVAILABLE", Offline: true}))
		clear(a.Credential)
		status, err = r.Status(ctx)
		require.NoError(t, err)
		require.Equal(t, reason, status.Runtime.Reason)
		require.Equal(t, lease, status.OfflineLeaseUntil)
		m206Activate(t, r, key)
		require.NoError(t, r.CheckWrite(ctx))
	}
	// Old replies cannot override a later denial.
	old, err := r.Begin(ctx)
	require.NoError(t, err)
	fresh, err := r.Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, r.Accept(ctx, fresh, "check", licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "SUSPENDED"}))
	require.Error(t, r.Accept(ctx, old, "check", m206Signed(t, r, key, old), nil))
	clear(old.Credential)
	clear(fresh.Credential)
	require.True(t, biz.IsLicenseReadOnly(r.CheckWrite(ctx)))
	m206Activate(t, r, key)
	require.NoError(t, r.latchDenial(ctx, old, "REVOKED"))
	require.NoError(t, r.CheckWrite(ctx), "an old event-failure fallback cannot block a newer accepted grant")
	// Cancellation does not hold a request-owned lock; the following call still completes.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = r.Begin(cancelled)
	require.Error(t, err)
	m206Activate(t, r, key)
	rows, err := r.client.LicenseEvent.Query().All(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, rows)
}
func TestM206ClockRollbackAcrossRestart_U023(t *testing.T) {
	c := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r, key := m206Runtime(t, c)
	m206Activate(t, r, key)
	ctx := t.Context()
	now := r.Now()
	require.NoError(t, r.CheckWrite(ctx))
	for i := 1; i <= 5; i++ {
		r.Now = func() time.Time { return now.Add(-time.Duration(i) * time.Minute) }
		require.NoError(t, r.CheckWrite(ctx))
	}
	r.Now = func() time.Time { return now.Add(-5*time.Minute - time.Nanosecond) }
	require.True(t, biz.IsLicenseReadOnly(r.CheckWrite(ctx)))
	restarted := NewLicenseRuntimeRepo(r.client, r.secrets, r.Key, r.Machine, r.driver, r.Center)
	restarted.Now = func() time.Time { return now.Add(time.Minute) }
	require.True(t, biz.IsLicenseReadOnly(restarted.CheckWrite(ctx)), "catch-up and restart cannot clear the latch")
	a, err := restarted.Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, restarted.Accept(ctx, a, "check", licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "LICENSE_NETWORK_UNAVAILABLE", Offline: true}))
	clear(a.Credential)
	require.True(t, biz.IsLicenseReadOnly(restarted.CheckWrite(ctx)))
	m206Activate(t, restarted, key)
	require.NoError(t, restarted.CheckWrite(ctx))
}

func TestM206TaskOnlyTimeAndRollbackLatch_U023(t *testing.T) {
	c := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r, key := m206Runtime(t, c)
	m206Activate(t, r, key)
	r.InstallWriteGuard()
	ctx := t.Context()
	now := r.Now().Add(2 * time.Hour)
	r.Now = func() time.Time { return now }
	require.NoError(t, r.CheckWriteClient(ctx, r.client))
	row, err := r.client.LicenseRuntime.Get(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, now, *row.LastTrustedAt)
	now = now.Add(-5*time.Minute - time.Nanosecond)
	// A rejected business transaction must not roll back the separately observed clock denial.
	require.True(t, biz.IsLicenseReadOnly(c.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		return tx.UserGroup.Create().SetName("TEST ONLY clock denied").Exec(ctx)
	})))
	now = now.Add(6 * time.Minute)
	require.True(t, biz.IsLicenseReadOnly(r.CheckWriteClient(ctx, r.client)))
	m206Activate(t, r, key)
	require.NoError(t, r.CheckWriteClient(ctx, r.client))
}
func TestM206RejectBadSubjectsSignaturesAndGenerations(t *testing.T) {
	for _, kind := range []string{"signature", "deployment", "machine", "generation", "license", "stale"} {
		t.Run(kind, func(t *testing.T) {
			c := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
			r, key := m206Runtime(t, c)
			m206Activate(t, r, key)
			a, err := r.Begin(t.Context())
			require.NoError(t, err)
			defer clear(a.Credential)
			signed := m206Signed(t, r, key, a)
			g, err := licenseproto.VerifyGrant(signed, r.Key)
			require.NoError(t, err)
			switch kind {
			case "signature":
				signed.Signature = "TEST ONLY invalid"
			case "deployment":
				g.DeploymentID = "22345678-1234-4234-8234-123456789abc"
			case "machine":
				g.MachineCodeHash = strings.Repeat("b", 64)
			case "generation":
				g.BindingGeneration = 1
			case "license":
				g.LicenseID = 2
			case "stale":
				g.IssuedAt = r.Now().Add(-time.Minute).Format(time.RFC3339)
			}
			if kind != "signature" {
				signed, err = licenseproto.SignGrant(g, key)
				require.NoError(t, err)
			}
			require.Error(t, r.Accept(t.Context(), a, "check", signed, nil))
			require.True(t, biz.IsLicenseReadOnly(r.CheckWrite(t.Context())))
		})
	}
}
func TestM206AllWritesAndTaskWait_R_LIC_05(t *testing.T) {
	c := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r, key := m206Runtime(t, c)
	ctx := appViewer.NewSystemViewerContext(t.Context())
	now := r.Now()
	system := NewSystemRepo(c)
	id := m205Task(t, system, "test-only-license-wait", biz.TaskOptions{})
	r.InstallWriteGuard()
	representatives := []func() error{
		func() error { return r.client.UserGroup.Create().SetName("TEST ONLY denied").Exec(ctx) },
		func() error { return r.client.Role.Create().SetName("TEST ONLY").SetCode("test:denied").Exec(ctx) },
		func() error { return r.client.CDNSetting.Update().SetValueJSON(map[string]any{}).Exec(ctx) },
		func() error { return r.client.Announcement.Create().SetTitle("TEST ONLY").SetContent("test").Exec(ctx) },
		func() error {
			return r.client.DictType.Create().SetTypeName("TEST ONLY").SetTypeCode("test-only").Exec(ctx)
		},
	}
	for _, write := range representatives {
		require.True(t, biz.IsLicenseReadOnly(write()))
	}
	job, err := system.ClaimTask(ctx, now, nil)
	require.NoError(t, err)
	require.Nil(t, job)
	waiting, err := r.client.Outbox.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, outbox.StatusPENDING, waiting.Status)
	require.Zero(t, waiting.Attempts)
	require.Nil(t, waiting.FirstFailedAt)
	require.Equal(t, "LICENSE_READ_ONLY", waiting.LastError)
	m206Activate(t, r, key)
	job, err = system.ClaimTask(ctx, now, nil)
	require.NoError(t, err)
	require.NotNil(t, job)
	a, err := r.Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, r.Accept(ctx, a, "check", licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "SUSPENDED"}))
	clear(a.Credential)
	_, err = system.CheckpointTask(ctx, job, now)
	require.True(t, biz.IsLicenseReadOnly(err))
	require.NoError(t, system.FinishTask(ctx, job, now, &biz.TaskPaused{}, ""))
	waiting, err = r.client.Outbox.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, outbox.StatusRETRY, waiting.Status)
	require.Equal(t, int32(1), waiting.Attempts, "the already-started licensed execution remains an attempt; waiting adds none")
	require.Nil(t, waiting.FirstFailedAt)
	// A security context cannot be used to mutate business data or account profile fields.
	security := biz.WithLicenseAction(ctx, routepolicy.LicenseSecurity)
	require.True(t, biz.IsLicenseReadOnly(r.client.UserGroup.Create().SetName("test-only").Exec(security)))
	require.NoError(t, ensureAccountSecurity(security, r.client, 1))
	_, err = r.client.AccountSecurity.Update().Where(accountsecurity.UserIDEQ(1)).AddVersion(1).Save(security)
	require.NoError(t, err)
	_, err = r.client.User.Update().SetNickname("TEST ONLY denied").Save(security)
	require.True(t, biz.IsLicenseReadOnly(err))
	m206Activate(t, r, key)
	job, err = system.ClaimTask(ctx, now, nil)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, system.FinishTask(ctx, job, now, nil, ""))
}

// R-LIC-03 / R-LIC-06: each check reports the nodes and sites that are not deleted.
func TestM206CheckAttemptReportsUsage(t *testing.T) {
	// no foreign keys: a counted site does not need the package it hangs on
	c := m202Repository(t, banTestClient(t), "sqlite3")
	r, _ := m206Runtime(t, c)
	ctx := appViewer.NewSystemViewerContext(t.Context())
	before, err := r.Begin(ctx)
	require.NoError(t, err)
	require.Zero(t, before.Nodes)
	require.Zero(t, before.Sites)

	for i, deleted := range []bool{false, false, true} {
		row := c.client.Node.Create().SetName(fmt.Sprintf("FAKE usage node %d", i)).SetAreaID(1).SetMainIP(fmt.Sprintf("192.0.2.%d", i+1))
		if deleted {
			row.SetDeletedAt(time.Now())
		}
		require.NoError(t, row.Exec(ctx))
	}
	require.NoError(t, c.client.Site.Create().SetUserID(1).SetUserPackageID(1).SetSettings([]byte(`{}`)).Exec(ctx))

	after, err := r.Begin(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(2), after.Nodes)
	require.Equal(t, uint64(1), after.Sites)
}
