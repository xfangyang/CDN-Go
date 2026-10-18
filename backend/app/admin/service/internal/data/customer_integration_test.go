//go:build integration

package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/emailverification"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/usercredential"
	"cdn-go/app/admin/service/internal/data/ent/usergroup"
	"cdn-go/app/admin/service/internal/data/ent/usermfafactor"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"errors"
	"fmt"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestM202PostgresAtomicEmailAndAccountWrites_R_AUTH_03_04(t *testing.T) {
	r := m202Repository(t, idempotencyPostgres(t, true), "postgres")
	ctx := appViewer.NewSystemViewerContext(context.Background())
	m202Enable(t, r)
	email := "test-only-concurrent@example.invalid"
	var issued atomic.Int32
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			if r.IssueEmail(ctx, "cdn-user", "REGISTER", email, 0) == nil {
				issued.Add(1)
			}
		})
	}
	group.Wait()
	require.Equal(t, int32(1), issued.Load())
	code := m202Code(t, r, email, "REGISTER")
	encrypted := m202Encrypted(t, m202Password)
	var registered atomic.Int32
	for range 8 {
		group.Go(func() {
			if r.RegisterCustomer(ctx, &pb.RegisterCustomerRequest{Username: "test-only-concurrent", Email: email, Code: code, Password: encrypted}) == nil {
				registered.Add(1)
			}
		})
	}
	group.Wait()
	require.Equal(t, int32(1), registered.Load())
	u, err := r.client.User.Query().Where(user.UsernameEQ("test-only-concurrent")).Only(ctx)
	require.NoError(t, err)
	p, err := r.client.CustomerProfile.Query().Only(ctx)
	require.NoError(t, err)
	// A failed outbox insert must roll back verification material and its cooldown.
	failMail := true
	r.client.Outbox.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if failMail && m.Op().Is(ent.OpCreate) {
				return nil, errors.New("test-only-outbox-insert-failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	require.Error(t, r.IssueEmail(ctx, "cdn-user", "REGISTER", "test-only-mail-rollback@example.invalid", 0))
	count, err := r.client.EmailVerification.Query().Where(emailverification.EmailEQ("test-only-mail-rollback@example.invalid")).Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	failMail = false
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "REGISTER", "test-only-mail-rollback@example.invalid", 0))
	clock := r.Now().Add(time.Minute)
	r.Now = func() time.Time { return clock }
	// Reset on a disabled account must preserve disabled status and its TOTP factor.
	_, err = r.UpdateCustomer(ctx, &pb.UpdateCustomerRequest{Id: p.ID, Revision: p.Revision, Data: &pb.Customer{Status: pb.CustomerStatus_CUSTOMER_STATUS_DISABLED.Enum()}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"status"}}})
	require.NoError(t, err)
	sealed, err := r.secrets.Seal(fmt.Sprintf("master:totp:0:%d", u.ID), []byte("JBSWY3DPEHPK3PXP"))
	require.NoError(t, err) // Test-only TOTP material.
	factor, err := r.client.UserMfaFactor.Create().SetTenantID(0).SetUserID(u.ID).SetMethod(usermfafactor.MethodTotp).SetSecretHash(sealed).Save(ctx)
	require.NoError(t, err)
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "RESET_PASSWORD", email, 0))
	reset := m202Code(t, r, email, "RESET_PASSWORD")
	credential, err := r.client.UserCredential.Query().Where(usercredential.UserIDEQ(u.ID), usercredential.IdentityTypeEQ(usercredential.IdentityTypeUsername)).Only(ctx)
	require.NoError(t, err)
	failSecurity := true
	r.client.AccountSecurity.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if failSecurity && m.Op().Is(ent.OpUpdateOne) {
				return nil, errors.New("test-only-reset-final-write-failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	nextPassword := m202Encrypted(t, "Test-only-after-reset-password8!")
	require.Error(t, r.ResetEmailPassword(ctx, "cdn-user", email, reset, nextPassword))
	after, err := r.client.UserCredential.Get(ctx, credential.ID)
	require.NoError(t, err)
	require.True(t, valueString(after.Credential) == valueString(credential.Credential), "rollback preserves the old hash")
	v, err := r.client.EmailVerification.Query().Where(emailverification.EmailEQ(email), emailverification.PurposeEQ(emailverification.PurposeRESET_PASSWORD)).Only(ctx)
	require.NoError(t, err)
	require.Nil(t, v.ConsumedAt)
	failSecurity = false
	var resetWins atomic.Int32
	for range 4 {
		group.Go(func() {
			if r.ResetEmailPassword(ctx, "cdn-user", email, reset, nextPassword) == nil {
				resetWins.Add(1)
			}
		})
	}
	group.Wait()
	require.Equal(t, int32(1), resetWins.Load())
	u, err = r.client.User.Get(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, user.StatusDisabled, *u.Status)
	stored, err := r.client.UserMfaFactor.Get(ctx, factor.ID)
	require.NoError(t, err)
	require.True(t, valueString(stored.SecretHash) == sealed)
	// Cross-portal recovery cannot consume a customer's proof.
	require.Error(t, r.ResetEmailPassword(ctx, "cdn-admin", email, reset, m202Encrypted(t, "Test-only-crossed-password9!")))
}

// R-AUTH-03/U-020/026: group selection and attempts remain atomic under real PostgreSQL contention.
func TestM202PostgresDefaultGroupAndAttemptConcurrency(t *testing.T) {
	r := m202Repository(t, idempotencyPostgres(t, true), "postgres")
	ctx := appViewer.NewSystemViewerContext(context.Background())
	m202Enable(t, r)
	g, err := r.CreateGroup(ctx, &pb.CreateUserGroupRequest{Data: &pb.UserGroup{Name: trans.Ptr("test-only-concurrent-default")}})
	require.NoError(t, err)
	email := "test-only-group-race@example.invalid"
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "REGISTER", email, 0))
	code := m202Code(t, r, email, "REGISTER")
	encrypted := m202Encrypted(t, m202Password)
	var wait sync.WaitGroup
	var registerErr, switchErr error
	wait.Go(func() {
		registerErr = r.RegisterCustomer(ctx, &pb.RegisterCustomerRequest{Username: "test-only-group-race", Email: email, Code: code, Password: encrypted})
	})
	wait.Go(func() {
		_, switchErr = r.SetDefaultGroup(ctx, &pb.SetDefaultUserGroupRequest{Id: g.Id, Revision: g.Revision})
	})
	wait.Wait()
	require.NoError(t, registerErr)
	require.NoError(t, switchErr)
	count, err := r.client.UserGroup.Query().Where(usergroup.IsDefaultEQ(true)).Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	cfg, err := r.GetRegistration(ctx)
	require.NoError(t, err)
	require.Equal(t, g.Id, cfg.DefaultUserGroupId)
	profile, err := r.client.CustomerProfile.Query().Only(ctx)
	require.NoError(t, err)
	_, err = r.GetGroup(ctx, profile.UserGroupID)
	require.NoError(t, err)
	require.Error(t, r.DeleteGroup(ctx, profile.UserGroupID))
	email = "test-only-attempt-race@example.invalid"
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "REGISTER", email, 0))
	code = m202Code(t, r, email, "REGISTER")
	wrong := "000000"
	if wrong == code {
		wrong = "111111"
	}
	for range 8 {
		wait.Go(func() {
			_ = r.RegisterCustomer(ctx, &pb.RegisterCustomerRequest{Username: "test-only-attempt-race", Email: email, Code: wrong, Password: encrypted})
		})
	}
	wait.Wait()
	v, err := r.client.EmailVerification.Query().Where(emailverification.EmailEQ(email)).Only(ctx)
	require.NoError(t, err)
	require.Equal(t, int32(5), v.Attempts)
	require.Error(t, r.RegisterCustomer(ctx, &pb.RegisterCustomerRequest{Username: "test-only-attempt-race", Email: email, Code: code, Password: encrypted}))
}

// §6.4: concurrent task workers claim different rows, never duplicate a live lease.
func TestM202PostgresOutboxConcurrentClaims(t *testing.T) {
	r := m202Repository(t, idempotencyPostgres(t, true), "postgres")
	ctx := context.Background()
	for range 4 {
		require.NoError(t, r.TestMail(ctx, "test-only-workers@example.invalid"))
	}
	var wait sync.WaitGroup
	ids := make(chan uint64, 8)
	errs := make(chan error, 8)
	for range 8 {
		wait.Go(func() {
			job, err := r.ClaimMail(ctx, r.Now())
			if err != nil {
				errs <- err
			}
			if job != nil {
				ids <- job.ID
			}
		})
	}
	wait.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	unique := map[uint64]bool{}
	for id := range ids {
		require.False(t, unique[id])
		unique[id] = true
	}
	require.Len(t, unique, 4)
}
