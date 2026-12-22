package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/emailverification"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/crypto"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	utilcrypto "github.com/tx7do/go-utils/crypto"
	"github.com/tx7do/go-utils/password"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"regexp"
	"strings"
	"testing"
	"time"
)

const m202Password = "Test-only-customer-password7!"

func m202Repository(t *testing.T, client *ent.Client, driver string) *CustomerRepo {
	t.Helper()
	wrapped := crud.NewEntClient[*ent.Client](client, nil)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { require.NoError(t, rdb.Close()) })
	credentials := NewUserCredentialRepoForTest(wrapped, password.NewBCryptCrypto(), NewConfigRepoForTest(wrapped, rdb))
	secrets, err := crypto.NewKeyring("test-only", map[string][]byte{"test-only": []byte("fake-test-key-000000000000000000")})
	require.NoError(t, err)
	repo := &CustomerRepo{client: client, credentials: credentials, secrets: secrets, driver: driver, Now: func() time.Time { return time.Date(2026, 10, 18, 1, 0, 0, 0, time.UTC) }}
	ctx := appViewer.NewSystemViewerContext(context.Background())
	require.NoError(t, repo.Initialize(ctx))
	require.NoError(t, repo.Initialize(ctx))
	_, err = client.Role.Create().SetTenantID(0).SetName("test-only-customer-role").SetCode("cdn_customer").Save(ctx)
	require.NoError(t, err)
	mail, err := repo.GetMail(ctx)
	require.NoError(t, err)
	_, err = repo.UpdateMail(ctx, &pb.UpdateMailSettingRequest{Revision: mail.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"host", "port", "from", "tls_mode"}}, Data: &pb.MailSetting{Host: trans.Ptr("127.0.0.1"), Port: trans.Ptr(uint32(2525)), From: trans.Ptr("test-only@example.invalid"), TlsMode: trans.Ptr("NONE")}})
	require.NoError(t, err)
	return repo
}
func m202Encrypted(t *testing.T, plain string) string {
	t.Helper()
	raw, err := utilcrypto.AesEncrypt([]byte(plain), utilcrypto.DefaultAESKey, nil)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}
func m202Code(t *testing.T, r *CustomerRepo, email, purpose string) string {
	t.Helper()
	ctx := context.Background()
	v, err := r.client.EmailVerification.Query().Where(emailverification.EmailEQ(email), emailverification.PurposeEQ(emailverification.Purpose(purpose))).Order(ent.Desc(emailverification.FieldSentAt)).First(ctx)
	require.NoError(t, err)
	jobs, err := r.client.Outbox.Query().Where(outbox.TypeEQ("MAIL")).Order(ent.Desc(outbox.FieldID)).All(ctx)
	require.NoError(t, err)
	for _, job := range jobs {
		raw, err := r.secrets.Open("master:mail-outbox:"+job.EventKey, job.PayloadCiphertext)
		require.NoError(t, err)
		var payload biz.MasterMail
		require.NoError(t, json.Unmarshal(raw, &payload))
		clear(raw)
		if payload.VerificationID == v.ID && payload.VerificationHash == v.CodeHash {
			code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(payload.Body)
			require.True(t, code != "")
			return code
		}
	}
	t.Fatal("verification has no matching encrypted mail")
	return ""
}
func m202Enable(t *testing.T, r *CustomerRepo) {
	t.Helper()
	ctx := context.Background()
	cfg, err := r.GetRegistration(ctx)
	require.NoError(t, err)
	_, err = r.UpdateRegistration(ctx, &pb.UpdateRegistrationSettingRequest{Data: &pb.RegistrationSetting{Enabled: true}, Revision: cfg.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"enabled"}}})
	require.NoError(t, err)
}
func TestM202CustomerEmailLifecycle_U026(t *testing.T) {
	client := enttest.NewEntClientForTest(t).Client()
	r := m202Repository(t, client, "sqlite3")
	ctx := appViewer.NewSystemViewerContext(context.Background())
	cfg, err := r.GetRegistration(ctx)
	require.NoError(t, err)
	require.False(t, cfg.Enabled)
	require.Error(t, r.IssueEmail(ctx, "cdn-user", "REGISTER", "test-only-closed@example.invalid", 0))
	initial, err := r.CreateCustomer(ctx, &pb.CreateCustomerRequest{Data: &pb.Customer{Username: trans.Ptr("test-only-manual"), Email: trans.Ptr("test-only-manual@example.invalid")}, Password: m202Encrypted(t, m202Password)})
	require.NoError(t, err)
	require.False(t, initial.EmailVerified)
	uid := uint32(initial.UserId)
	resolved, err := r.credentials.ResolveVerifiedCustomerEmail(ctx, initial.GetEmail())
	require.NoError(t, err)
	require.Equal(t, initial.GetEmail(), resolved)
	before, err := client.Outbox.Query().Count(ctx)
	require.NoError(t, err)
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "RESET_PASSWORD", initial.GetEmail(), 0))
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "RESET_PASSWORD", "test-only-unknown@example.invalid", 0))
	require.Error(t, r.IssueEmail(ctx, "cdn-user", "RESET_PASSWORD", initial.GetEmail(), 0))
	require.Error(t, r.IssueEmail(ctx, "cdn-user", "RESET_PASSWORD", "test-only-unknown@example.invalid", 0))
	after, err := client.Outbox.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, before, after)
	clock := r.Now().Add(time.Minute)
	r.Now = func() time.Time { return clock }
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "BIND_EMAIL", initial.GetEmail(), uid))
	code := m202Code(t, r, initial.GetEmail(), "BIND_EMAIL")
	require.Error(t, r.BindEmail(ctx, "cdn-user", uid, initial.GetEmail(), code, m202Encrypted(t, "Test-only-wrong-password7!")))
	require.NoError(t, r.BindEmail(ctx, "cdn-user", uid, initial.GetEmail(), code, m202Encrypted(t, m202Password)))
	require.Error(t, r.BindEmail(ctx, "cdn-user", uid, initial.GetEmail(), code, m202Encrypted(t, m202Password)))
	resolved, err = r.credentials.ResolveVerifiedCustomerEmail(ctx, initial.GetEmail())
	require.NoError(t, err)
	require.Equal(t, initial.GetUsername(), resolved)
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "BIND_EMAIL", "test-only-replacement@example.invalid", uid))
	next := m202Code(t, r, "test-only-replacement@example.invalid", "BIND_EMAIL")
	owner, err := r.emailOwner(ctx, client, initial.GetEmail(), "cdn-user")
	require.NoError(t, err)
	require.NotNil(t, owner, "old verified address remains until success")
	fail := true
	client.AccountSecurity.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail && m.Op().Is(ent.OpUpdateOne) {
				return nil, errors.New("test-only-injected-security-write")
			}
			return next.Mutate(ctx, m)
		})
	})
	require.Error(t, r.BindEmail(ctx, "cdn-user", uid, "test-only-replacement@example.invalid", next, m202Encrypted(t, m202Password)))
	owner, err = r.emailOwner(ctx, client, initial.GetEmail(), "cdn-user")
	require.NoError(t, err)
	require.NotNil(t, owner)
	fail = false
	require.NoError(t, r.BindEmail(ctx, "cdn-user", uid, "test-only-replacement@example.invalid", next, m202Encrypted(t, m202Password)))
	owner, err = r.emailOwner(ctx, client, initial.GetEmail(), "cdn-user")
	require.NoError(t, err)
	require.Nil(t, owner)
	current, err := r.GetCustomer(ctx, initial.Id)
	require.NoError(t, err)
	clock = clock.Add(time.Minute)
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "RESET_PASSWORD", current.GetEmail(), 0))
	oldCode := m202Code(t, r, current.GetEmail(), "RESET_PASSWORD")
	updated, err := r.UpdateCustomer(ctx, &pb.UpdateCustomerRequest{Id: current.Id, Revision: current.Revision, Data: &pb.Customer{Email: trans.Ptr("test-only-admin-replaced@example.invalid")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"email"}}})
	require.NoError(t, err)
	require.False(t, updated.EmailVerified)
	require.Error(t, r.ResetEmailPassword(ctx, "cdn-user", current.GetEmail(), oldCode, m202Encrypted(t, "Test-only-recovered-password8!")))
	owner, err = r.emailOwner(ctx, client, current.GetEmail(), "cdn-user")
	require.NoError(t, err)
	require.Nil(t, owner)
	state, err := client.AccountSecurity.Query().Where(accountsecurity.UserIDEQ(uint64(uid))).Only(ctx)
	require.NoError(t, err)
	require.Greater(t, state.Version, uint64(3))
	profile, err := client.CustomerProfile.Query().Where(customerprofile.UserIDEQ(uint64(uid))).Only(ctx)
	require.NoError(t, err)
	require.Nil(t, profile.EmailVerifiedAt)
	actual, err := client.User.Get(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, user.StatusNormal, *actual.Status)
}
func TestM202RegistrationRollbackAndGroupRules_R_AUTH_03(t *testing.T) {
	r := m202Repository(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	ctx := appViewer.NewSystemViewerContext(context.Background())
	m202Enable(t, r)
	email := "test-only-register@example.invalid"
	require.NoError(t, r.IssueEmail(ctx, "cdn-user", "REGISTER", email, 0))
	code := m202Code(t, r, email, "REGISTER")
	fail := true
	r.client.CustomerProfile.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail && m.Op().Is(ent.OpCreate) {
				return nil, errors.New("test-only-profile-insert-failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	req := &pb.RegisterCustomerRequest{Username: "test-only-registered", Email: email, Code: code, Password: m202Encrypted(t, m202Password)}
	require.Error(t, r.RegisterCustomer(ctx, req))
	count, err := r.client.User.Query().Where(user.UsernameEQ(req.Username)).Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	fail = false
	require.NoError(t, r.RegisterCustomer(ctx, req))
	require.Error(t, r.RegisterCustomer(ctx, req))
	current, err := r.GetRegistration(ctx)
	require.NoError(t, err)
	other, err := r.CreateGroup(ctx, &pb.CreateUserGroupRequest{Data: &pb.UserGroup{Name: trans.Ptr("test-only-other")}})
	require.NoError(t, err)
	require.Error(t, r.DeleteGroup(ctx, current.DefaultUserGroupId))
	other, err = r.SetDefaultGroup(ctx, &pb.SetDefaultUserGroupRequest{Id: other.Id, Revision: other.Revision})
	require.NoError(t, err)
	require.Error(t, r.DeleteGroup(ctx, other.Id))
	require.Error(t, r.DeleteGroup(ctx, current.DefaultUserGroupId), "populated group remains protected after default changes")
	profile, err := r.client.CustomerProfile.Query().Only(ctx)
	require.NoError(t, err)
	require.Equal(t, current.DefaultUserGroupId, profile.UserGroupID)
	_, err = r.SetDefaultGroup(ctx, &pb.SetDefaultUserGroupRequest{Id: other.Id, Revision: other.Revision - 1})
	require.Error(t, err)
	empty, err := r.CreateGroup(ctx, &pb.CreateUserGroupRequest{Data: &pb.UserGroup{Name: trans.Ptr("test-only-empty")}})
	require.NoError(t, err)
	require.NoError(t, r.DeleteGroup(ctx, empty.Id))
	var plaintext string
	jobs, err := r.client.Outbox.Query().All(ctx)
	require.NoError(t, err)
	for _, job := range jobs {
		plaintext += job.PayloadCiphertext
	}
	require.False(t, strings.Contains(plaintext, code), "verification material is encrypted at rest")
	all, err := r.ListCustomers(ctx, &paging.PagingRequest{})
	require.NoError(t, err)
	// 管理端列表按一批账号编号取账号名。 / Admin lists resolve account names by id set.
	named, err := r.ListCustomers(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: fmt.Sprintf(`{"userId__in":["%d"]}`, all.Items[0].GetUserId())}})
	require.NoError(t, err)
	require.Len(t, named.Items, 1)
	require.Equal(t, all.Items[0].GetUsername(), named.Items[0].GetUsername())
	listed, err := r.ListGroups(ctx, &paging.PagingRequest{})
	require.NoError(t, err)
	require.NotEmpty(t, listed.Items)
	for _, g := range listed.Items {
		stored, e := r.GetGroup(ctx, g.Id)
		require.NoError(t, e)
		require.Equal(t, stored.CreatedAt.AsTime(), g.CreatedAt.AsTime())
		require.Equal(t, stored.UpdatedAt.AsTime(), g.UpdatedAt.AsTime())
	}
	filtered, err := r.ListGroups(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"name__contains":"test-only-never-created"}`}})
	require.NoError(t, err)
	require.Empty(t, filtered.Items)
	require.Zero(t, filtered.Total)
}
