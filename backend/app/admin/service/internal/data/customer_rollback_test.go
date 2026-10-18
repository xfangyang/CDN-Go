package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/usercredential"
	"cdn-go/app/admin/service/internal/data/enttest"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"testing"
)

// U-026: administrator create and email replacement cannot leave partial identities or proofs.
func TestM202AdministratorCustomerRollback_U026(t *testing.T) {
	r := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	ctx := appViewer.NewSystemViewerContext(context.Background())
	failCreate, failUpdate := true, false
	r.client.AccountSecurity.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if (failCreate && m.Op().Is(ent.OpCreate)) || (failUpdate && m.Op().Is(ent.OpUpdateOne)) {
				return nil, errors.New("test-only-final-security-write-failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	req := &pb.CreateCustomerRequest{Data: &pb.Customer{Username: trans.Ptr("test-only-admin-rollback"), Email: trans.Ptr("test-only-admin-rollback@example.invalid")}, Password: m202Encrypted(t, m202Password)}
	_, err := r.CreateCustomer(ctx, req)
	require.Error(t, err)
	count, err := r.client.User.Query().Where(user.UsernameEQ(req.Data.GetUsername())).Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	count, err = r.client.UserCredential.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	count, err = r.client.UserRole.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	failCreate = false
	created, err := r.CreateCustomer(ctx, req)
	require.NoError(t, err)
	uid := uint32(created.UserId)
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "BIND_EMAIL", created.GetEmail(), uid))
	code := m202Code(t, r, created.GetEmail(), "BIND_EMAIL")
	require.NoError(t, r.BindEmail(ctx, "cdn-user", uid, created.GetEmail(), code, m202Encrypted(t, m202Password)))
	current, err := r.GetCustomer(ctx, created.Id)
	require.NoError(t, err)
	cred, err := r.client.UserCredential.Query().Where(usercredential.UserIDEQ(uid), usercredential.IdentityTypeEQ(usercredential.IdentityTypeUsername)).Only(ctx)
	require.NoError(t, err)
	change := &pb.UpdateCustomerRequest{Id: current.Id, Revision: current.Revision, Data: &pb.Customer{Email: trans.Ptr("test-only-other-after-rollback@example.invalid")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"email"}}}
	failUpdate = true
	_, err = r.UpdateCustomer(ctx, change)
	require.Error(t, err)
	unchanged, err := r.GetCustomer(ctx, current.Id)
	require.NoError(t, err)
	require.Equal(t, current.GetEmail(), unchanged.GetEmail())
	require.Equal(t, current.Revision, unchanged.Revision)
	require.True(t, unchanged.EmailVerified)
	owner, err := r.emailOwner(ctx, r.client, current.GetEmail(), "cdn-user")
	require.NoError(t, err)
	require.NotNil(t, owner)
	stored, err := r.client.UserCredential.Get(ctx, cred.ID)
	require.NoError(t, err)
	require.True(t, valueString(stored.Credential) == valueString(cred.Credential))
	failUpdate = false
	updated, err := r.UpdateCustomer(ctx, change)
	require.NoError(t, err)
	require.False(t, updated.EmailVerified)
}

func TestM202PanicReleasesTransactionAndLocks(t *testing.T) {
	r := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	ctx := context.Background()
	require.Panics(t, func() {
		_ = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			require.NoError(t, tx.UserGroup.Create().SetName("test-only-panic-group").Exec(ctx))
			panic("test-only-panic-before-commit")
		})
	})
	groups, err := r.client.UserGroup.Query().All(ctx)
	require.NoError(t, err)
	require.Len(t, groups, 1)
}
