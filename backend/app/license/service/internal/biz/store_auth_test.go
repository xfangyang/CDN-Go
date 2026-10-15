package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/auth"
	"context"
	"fmt"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/types/known/timestamppb"
	"net/url"
	"strings"
	"testing"
	"time"
)

type storeAuthRepo struct {
	a    *StoreLoginAccount
	fail bool
	hash string
}

func (r *storeAuthRepo) Secrets() SecretStore { return testSecrets{} }
func (r *storeAuthRepo) StoreAccountByID(context.Context, uint64) (*StoreLoginAccount, error) {
	if r.fail {
		return nil, fmt.Errorf("test-only-repository-failure")
	}
	if r.a == nil {
		return nil, nil
	}
	a := *r.a
	return &a, nil
}
func (r *storeAuthRepo) StoreAccountByEmail(ctx context.Context, email string) (*StoreLoginAccount, error) {
	a, err := r.StoreAccountByID(ctx, 1)
	if a != nil && a.Profile.Email != email {
		return nil, nil
	}
	return a, err
}
func (r *storeAuthRepo) IssueEmailCode(_ context.Context, _, _, hash, _ string, _ time.Time) error {
	if r.fail {
		return fmt.Errorf("test-only-repository-failure")
	}
	r.hash = hash
	return nil
}
func (r *storeAuthRepo) RegisterStoreAccount(_ context.Context, _, _, hash string, _ time.Time) error {
	r.hash = hash
	return nil
}
func (r *storeAuthRepo) ResetStorePassword(_ context.Context, _, _, hash string, _ time.Time) error {
	r.a.PasswordHash = hash
	r.a.Revision++
	return nil
}
func (r *storeAuthRepo) SetStoreTOTP(_ context.Context, _, revision uint64, cipher string) error {
	if r.fail {
		return fmt.Errorf("test-only-repository-failure")
	}
	if revision != r.a.Revision {
		return AdminError("CONFLICT_REVISION")
	}
	r.a.TOTPCiphertext = cipher
	r.a.Revision++
	return nil
}
func (r *storeAuthRepo) Permissions(context.Context, uint64) ([]string, []string, error) {
	return []string{"cdn:license_store:access"}, []string{"license_customer"}, nil
}
func storeAuthFixture(t *testing.T) (*StoreAuth, *storeAuthRepo, *authMemory, *time.Time) {
	t.Helper()
	now := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	hash, err := bcrypt.GenerateFromPassword([]byte("TestOnly-Store1!"), bcrypt.MinCost)
	require.NoError(t, err)
	repo := &storeAuthRepo{a: &StoreLoginAccount{SellerAccount: SellerAccount{ID: 9007199254740993, Revision: 1, Kind: "STORE", Enabled: true, PasswordHash: string(hash)}, Profile: &pb.StoreAccount{Id: 1, AccountId: 9007199254740993, CustomerId: 9007199254740994, Email: "test-only@example.invalid", EmailVerifiedAt: timestamppb.New(now)}}}
	cache := &authMemory{values: map[string][]byte{}}
	tokens, err := auth.NewStoreTokens([]byte(strings.Repeat("S", 32)), cache, func() time.Time { return now })
	require.NoError(t, err)
	return NewStoreAuth(repo, cache, tokens, func() time.Time { return now }), repo, cache, &now
}

// M1-05/R-AUTH-02/03/04: optional TOTP setup, limited login ticket, password reset and account revision.
func TestM105StoreAuthLifecycleAndCredentialSeparation(t *testing.T) {
	s, r, _, now := storeAuthFixture(t)
	ctx := t.Context()
	who := StoreIdentity{AccountID: r.a.ID, CustomerID: r.a.Profile.CustomerId}
	login, err := s.Login(ctx, &pb.StoreLoginRequest{Email: r.a.Profile.Email, Password: "TestOnly-Store1!"}, "192.0.2.1")
	require.NoError(t, err)
	_, identity, err := s.Authenticate(ctx, "Bearer "+login.AccessToken)
	require.NoError(t, err)
	require.Equal(t, who, identity)
	profile, err := s.Profile(ctx, who)
	require.NoError(t, err)
	require.Equal(t, who.CustomerID, profile.CustomerId)
	_, roles, err := s.Roles(ctx, who.AccountID)
	require.NoError(t, err)
	require.Contains(t, roles, "license_customer")
	enrollment, err := s.Enroll(ctx, who)
	require.NoError(t, err)
	uri, err := url.Parse(enrollment.EnrollmentUri)
	require.NoError(t, err)
	code, err := totp.GenerateCode(uri.Query().Get("secret"), *now)
	require.NoError(t, err)
	require.Error(t, s.SetTOTP(ctx, who, &pb.StoreTOTPRequest{Enabled: true, Password: "TEST ONLY wrong", Code: code}))
	require.NoError(t, s.SetTOTP(ctx, who, &pb.StoreTOTPRequest{Enabled: true, Password: "TestOnly-Store1!", Code: code}))
	_, _, err = s.Authenticate(ctx, "Bearer "+login.AccessToken)
	require.Error(t, err)
	_, err = s.Enroll(ctx, who)
	require.Error(t, err)
	*now = now.Add(30 * time.Second)
	pending, err := s.Login(ctx, &pb.StoreLoginRequest{Email: r.a.Profile.Email, Password: "TestOnly-Store1!"}, "192.0.2.1")
	require.NoError(t, err)
	require.True(t, pending.Ticket != "" && pending.AccessToken == "")
	_, _, err = s.Authenticate(ctx, "Bearer "+pending.Ticket)
	require.Error(t, err)
	code, err = totp.GenerateCode(uri.Query().Get("secret"), *now)
	require.NoError(t, err)
	_, err = s.Verify(ctx, &pb.StoreVerifyRequest{Ticket: pending.Ticket, Code: code}, "192.0.2.2")
	require.Error(t, err)
	verified, err := s.Verify(ctx, &pb.StoreVerifyRequest{Ticket: pending.Ticket, Code: code}, "192.0.2.1")
	require.NoError(t, err)
	p, _, err := s.Authenticate(ctx, "Bearer "+verified.AccessToken)
	require.NoError(t, err)
	require.NoError(t, s.Logout(ctx, p))
	_, _, err = s.Authenticate(ctx, "Bearer "+verified.AccessToken)
	require.Error(t, err)
	*now = now.Add(30 * time.Second)
	code, err = totp.GenerateCode(uri.Query().Get("secret"), *now)
	require.NoError(t, err)
	require.NoError(t, s.SetTOTP(ctx, who, &pb.StoreTOTPRequest{Password: "TestOnly-Store1!", Code: code}))
	require.Empty(t, r.a.TOTPCiphertext)
	login, err = s.Login(ctx, &pb.StoreLoginRequest{Email: r.a.Profile.Email, Password: "TestOnly-Store1!"}, "192.0.2.1")
	require.NoError(t, err)
	require.NoError(t, s.SendCode(ctx, &pb.StoreEmailRequest{Email: r.a.Profile.Email, Purpose: "RESET_PASSWORD"}, "192.0.2.1"))
	require.True(t, len(r.hash) > 6)
	require.NoError(t, s.Register(ctx, &pb.StoreRegisterRequest{Email: r.a.Profile.Email, Code: "123456", Password: "TestOnly-Changed2!"}, "192.0.2.1", true))
	_, _, err = s.Authenticate(ctx, "Bearer "+login.AccessToken)
	require.Error(t, err)
	require.NoError(t, s.Register(ctx, &pb.StoreRegisterRequest{Email: "test-only-new@example.invalid", Code: "123456", Password: "TestOnly-Changed2!"}, "192.0.2.1", false))
	require.True(t, len(r.hash) > 20)
}

// Invalid credentials, disabled/unverified identities and infrastructure failures cannot issue sessions.
func TestM105StoreAuthRejectsInvalidAndUnavailableInputs(t *testing.T) {
	s, r, cache, _ := storeAuthFixture(t)
	ctx := t.Context()
	who := StoreIdentity{AccountID: r.a.ID, CustomerID: r.a.Profile.CustomerId}
	for _, request := range []*pb.StoreEmailRequest{nil, {Email: "bad", Purpose: "REGISTER"}, {Email: r.a.Profile.Email, Purpose: "bad"}} {
		require.Error(t, s.SendCode(ctx, request, "192.0.2.1"))
	}
	for _, request := range []*pb.StoreRegisterRequest{nil, {Email: "bad", Code: "123456", Password: "TestOnly-Store1!"}, {Email: r.a.Profile.Email, Code: "1"}, {Email: r.a.Profile.Email, Code: "123456", Password: "weak"}} {
		require.Error(t, s.Register(ctx, request, "192.0.2.1", false))
	}
	for _, request := range []*pb.StoreLoginRequest{nil, {Email: "bad", Password: "x"}, {Email: r.a.Profile.Email, Password: "TEST ONLY wrong"}, {Email: r.a.Profile.Email, Password: "TestOnly-Store1!", Code: "123456"}} {
		_, err := s.Login(ctx, request, "192.0.2.1")
		require.Error(t, err)
	}
	for _, header := range []string{"", "Basic test-only", "Bearer test-only-invalid"} {
		_, _, err := s.Authenticate(ctx, header)
		require.Error(t, err)
	}
	for _, request := range []*pb.StoreVerifyRequest{nil, {}, {Ticket: strings.Repeat("x", 43), Code: "123456"}} {
		_, err := s.Verify(ctx, request, "192.0.2.1")
		require.Error(t, err)
	}
	require.Error(t, s.SetTOTP(ctx, who, nil))
	require.Error(t, s.SetTOTP(ctx, who, &pb.StoreTOTPRequest{Password: "TestOnly-Store1!", Enabled: false}))
	require.Error(t, s.SetTOTP(ctx, who, &pb.StoreTOTPRequest{Password: "TestOnly-Store1!", Enabled: true}))
	cache.fail = true
	_, err := s.Login(ctx, &pb.StoreLoginRequest{Email: r.a.Profile.Email, Password: "TestOnly-Store1!"}, "192.0.2.1")
	require.ErrorContains(t, err, "test-only-cache-failure")
	require.ErrorContains(t, s.SendCode(ctx, &pb.StoreEmailRequest{Email: r.a.Profile.Email, Purpose: "REGISTER"}, "192.0.2.1"), "test-only-cache-failure")
	_, err = s.Enroll(ctx, who)
	require.Error(t, err)
	cache.fail = false
	r.fail = true
	_, err = s.Login(ctx, &pb.StoreLoginRequest{Email: r.a.Profile.Email, Password: "TestOnly-Store1!"}, "192.0.2.1")
	require.ErrorContains(t, err, "test-only-repository-failure")
	_, err = s.Profile(ctx, who)
	require.Error(t, err)
}
