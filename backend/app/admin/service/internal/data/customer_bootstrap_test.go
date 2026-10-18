package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/usercredential"
	"cdn-go/app/admin/service/internal/data/enttest"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"testing"
)

// U-019/026: initialization fills missing profiles without resetting existing customer data.
func TestM202InitializeExistingCustomerWithoutResettingCredentials(t *testing.T) {
	r := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	ctx := appViewer.NewSystemViewerContext(context.Background())
	u, err := r.client.User.Create().SetUsername("test-only-prior-customer").SetEmail("test-only-prior@example.invalid").SetUserType("CUSTOMER").SetTenantID(0).Save(ctx)
	require.NoError(t, err)
	_, err = r.client.UserCredential.Create().SetTenantID(0).SetUserID(u.ID).SetIdentityType(usercredential.IdentityTypeEmail).SetIdentifier(*u.Email).SetCredentialType(usercredential.CredentialTypeCustom).SetCredential("test-only-unverified-alias").Save(ctx)
	require.NoError(t, err)
	require.NoError(t, r.Initialize(ctx))
	require.NoError(t, r.Initialize(ctx))
	profile, err := r.client.CustomerProfile.Query().Where(customerprofile.UserIDEQ(uint64(u.ID))).Only(ctx)
	require.NoError(t, err)
	require.Nil(t, profile.EmailVerifiedAt)
	count, err := r.client.UserCredential.Query().Where(usercredential.UserIDEQ(u.ID), usercredential.IdentityTypeEQ(usercredential.IdentityTypeEmail)).Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	created, err := r.CreateCustomer(ctx, &pb.CreateCustomerRequest{Data: &pb.Customer{Username: trans.Ptr("test-only-keep-customer"), Email: trans.Ptr("test-only-keep@example.invalid")}, Password: m202Encrypted(t, m202Password)})
	require.NoError(t, err)
	now := r.Now()
	_, err = r.client.CustomerProfile.UpdateOneID(created.Id).SetEmailVerifiedAt(now).SetRemark("test-only-preserved").Save(ctx)
	require.NoError(t, err)
	require.NoError(t, r.Initialize(ctx))
	stored, err := r.GetCustomer(ctx, created.Id)
	require.NoError(t, err)
	require.True(t, stored.EmailVerified)
	require.Equal(t, "test-only-preserved", stored.GetRemark())
}

// U-026: correct material cannot be consumed by another user, portal or purpose.
func TestM202BindingProofIsolation_U026(t *testing.T) {
	r := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	ctx := appViewer.NewSystemViewerContext(context.Background())
	m202Enable(t, r)
	a, err := r.CreateCustomer(ctx, &pb.CreateCustomerRequest{Data: &pb.Customer{Username: trans.Ptr("test-only-owner-a"), Email: trans.Ptr("test-only-owner-a@example.invalid")}, Password: m202Encrypted(t, m202Password)})
	require.NoError(t, err)
	b, err := r.CreateCustomer(ctx, &pb.CreateCustomerRequest{Data: &pb.Customer{Username: trans.Ptr("test-only-owner-b"), Email: trans.Ptr("test-only-owner-b@example.invalid")}, Password: m202Encrypted(t, m202Password)})
	require.NoError(t, err)
	target := "test-only-binding-new@example.invalid"
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "BIND_EMAIL", target, uint32(a.UserId)))
	code := m202Code(t, r, target, "BIND_EMAIL")
	encrypted := m202Encrypted(t, m202Password)
	require.Error(t, r.BindEmail(ctx, "cdn-user", uint32(b.UserId), target, code, encrypted))
	require.Error(t, r.BindEmail(ctx, "cdn-admin", uint32(a.UserId), target, code, encrypted))
	require.Error(t, r.BindEmail(ctx, "invalid-portal", uint32(a.UserId), target, code, encrypted))
	require.Error(t, r.RegisterCustomer(ctx, &pb.RegisterCustomerRequest{Username: "test-only-cross-purpose", Email: target, Code: code, Password: encrypted}))
	require.NoError(t, r.BindEmail(ctx, "cdn-user", uint32(a.UserId), target, code, encrypted))
	unchanged, err := r.GetCustomer(ctx, b.Id)
	require.NoError(t, err)
	require.Equal(t, b.GetEmail(), unchanged.GetEmail())
	require.False(t, unchanged.EmailVerified)
}
