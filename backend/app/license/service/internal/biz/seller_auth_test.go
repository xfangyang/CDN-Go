package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/auth"
	"context"
	"fmt"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

type authMemory struct {
	values map[string][]byte
	fail   bool
}

func (c *authMemory) Put(_ context.Context, k string, v []byte, _ time.Duration) error {
	if c.fail {
		return fmt.Errorf("test-only-cache-failure")
	}
	c.values[k] = append([]byte{}, v...)
	return nil
}
func (c *authMemory) Get(_ context.Context, k string) ([]byte, error) {
	if c.fail {
		return nil, fmt.Errorf("test-only-cache-failure")
	}
	return c.values[k], nil
}
func (c *authMemory) Delete(_ context.Context, k string) error { delete(c.values, k); return nil }
func (c *authMemory) Take(ctx context.Context, k string) ([]byte, error) {
	v, e := c.Get(ctx, k)
	delete(c.values, k)
	return v, e
}
func (c *authMemory) Attempt(ctx context.Context, k string, _ int64, ttl time.Duration) (int64, error) {
	v, e := c.Get(ctx, k)
	if e != nil {
		return 0, e
	}
	n, _ := strconv.ParseInt(string(v), 10, 64)
	n++
	return n, c.Put(ctx, k, []byte(fmt.Sprint(n)), ttl)
}
func (c *authMemory) Touch(context.Context, string, time.Duration) error { return nil }
func (c *authMemory) Once(ctx context.Context, k string, ttl time.Duration) (bool, error) {
	v, e := c.Get(ctx, k)
	if e != nil {
		return false, e
	}
	if len(v) > 0 {
		return false, nil
	}
	return true, c.Put(ctx, k, []byte("1"), ttl)
}

type authRepo struct {
	a    *SellerAccount
	fail bool
}

func (r *authRepo) AccountByID(context.Context, uint64) (*SellerAccount, error) {
	a := *r.a
	return &a, nil
}
func (r *authRepo) AccountByName(_ context.Context, name string) (*SellerAccount, error) {
	if name != r.a.Username {
		return nil, nil
	}
	return r.AccountByID(context.Background(), r.a.ID)
}
func (r *authRepo) CompleteSetup(_ context.Context, a *SellerAccount, password, cipher string) error {
	if r.fail {
		return fmt.Errorf("test-only-setup-failure")
	}
	if r.a.Revision != a.Revision {
		return AdminError("CONFLICT_REVISION")
	}
	if password != "" {
		r.a.PasswordHash = password
	}
	r.a.TOTPCiphertext = cipher
	r.a.MustChange = false
	r.a.Revision++
	return nil
}
func (r *authRepo) Secrets() SecretStore { return testSecrets{} }
func (r *authRepo) Permissions(context.Context, uint64) ([]string, []string, error) {
	return []string{"cdn:license_account:read"}, []string{"test_only"}, nil
}

type captchaFake struct{ ok bool }

func (c captchaFake) Verify(context.Context, string, string) (bool, error) { return c.ok, nil }
func sellerFixture(t *testing.T) (*SellerAuth, *authRepo, *authMemory, *time.Time) {
	t.Helper()
	now := time.Date(2026, 10, 15, 1, 0, 0, 0, time.UTC)
	hash, err := bcrypt.GenerateFromPassword([]byte("TestOnly-Original1!"), bcrypt.MinCost)
	require.NoError(t, err)
	repo := &authRepo{a: &SellerAccount{ID: 9007199254740993, Revision: 1, Kind: "SELLER", Username: "test-only", PasswordHash: string(hash), Enabled: true, MustChange: true}}
	cache := &authMemory{values: map[string][]byte{}}
	tokens, err := auth.NewTokens([]byte(strings.Repeat("T", 32)), cache, func() time.Time { return now })
	require.NoError(t, err)
	return NewSellerAuth(repo, cache, tokens, captchaFake{true}, func() time.Time { return now }), repo, cache, &now
}
func loginForTest(t *testing.T, s *SellerAuth) *pb.SellerLoginResponse {
	t.Helper()
	out, err := s.Login(t.Context(), &pb.SellerLoginRequest{Username: "test-only", Password: "TestOnly-Original1!", CaptchaId: "test-only", CaptchaValue: "test-only"}, "192.0.2.1")
	require.NoError(t, err)
	return out
}
func enrollmentCode(t *testing.T, out *pb.SellerLoginResponse, now time.Time) string {
	t.Helper()
	u, err := url.Parse(out.EnrollmentUri)
	require.NoError(t, err)
	code, err := totp.GenerateCode(u.Query().Get("secret"), now)
	require.NoError(t, err)
	return code
}

// M1-04/R-AUTH-02/05：初始化没有正式 token，必须改密且确认 TOTP，正式会话可撤销。
func TestM104SellerSetupAndSession(t *testing.T) {
	s, r, _, now := sellerFixture(t)
	out := loginForTest(t, s)
	require.Empty(t, out.AccessToken)
	require.NotEmpty(t, out.Ticket)
	require.True(t, out.MustChangePassword)
	_, err := s.Authenticate(t.Context(), "Bearer "+out.Ticket)
	require.Error(t, err)
	code := enrollmentCode(t, out, *now)
	result, err := s.Verify(t.Context(), &pb.SellerVerifyRequest{Ticket: out.Ticket, Code: code, NewPassword: "TestOnly-Changed2!"}, "192.0.2.1")
	require.NoError(t, err)
	require.False(t, r.a.MustChange)
	require.NotEmpty(t, r.a.TOTPCiphertext)
	p, err := s.Authenticate(t.Context(), "Bearer "+result.AccessToken)
	require.NoError(t, err)
	require.Equal(t, r.a.ID, p.ID)
	profile, err := s.Profile(t.Context(), p)
	require.NoError(t, err)
	require.Equal(t, r.a.ID, profile.Id)
	_, err = s.Verify(t.Context(), &pb.SellerVerifyRequest{Ticket: out.Ticket, Code: code, NewPassword: "TestOnly-Changed2!"}, "192.0.2.1")
	require.Error(t, err)
	require.NoError(t, s.Logout(t.Context(), p))
	_, err = s.Authenticate(t.Context(), "Bearer "+result.AccessToken)
	require.Error(t, err)
}

// M1-04：错误身份、验证码、受限票据、密码策略和最多五次验证。
func TestM104SellerRejectsInvalidSetup(t *testing.T) {
	for _, name := range []string{"ip", "weak", "too-long", "unchanged", "revision", "disabled", "kind", "bad-code", "setup-failure", "expired", "cache"} {
		t.Run(name, func(t *testing.T) {
			s, r, c, now := sellerFixture(t)
			out := loginForTest(t, s)
			code := enrollmentCode(t, out, *now)
			request := &pb.SellerVerifyRequest{Ticket: out.Ticket, Code: code, NewPassword: "TestOnly-Changed2!"}
			ip := "192.0.2.1"
			switch name {
			case "ip":
				ip = "192.0.2.2"
			case "weak":
				request.NewPassword = "weak"
			case "too-long":
				request.NewPassword = "TestOnly-" + strings.Repeat("A", 64)
			case "unchanged":
				request.NewPassword = "TestOnly-Original1!"
			case "revision":
				r.a.Revision++
			case "disabled":
				r.a.Enabled = false
			case "kind":
				r.a.Kind = "STORE"
			case "bad-code":
				request.Code = "bad"
			case "setup-failure":
				r.fail = true
			case "expired":
				delete(c.values, auth.Key("ticket", out.Ticket))
			case "cache":
				c.fail = true
			}
			_, err := s.Verify(t.Context(), request, ip)
			require.Error(t, err)
			require.True(t, r.a.MustChange)
		})
	}
	s, _, _, now := sellerFixture(t)
	out := loginForTest(t, s)
	for range 5 {
		_, err := s.Verify(t.Context(), &pb.SellerVerifyRequest{Ticket: out.Ticket, Code: "bad", NewPassword: "TestOnly-Changed2!"}, "192.0.2.1")
		require.Error(t, err)
	}
	_, err := s.Verify(t.Context(), &pb.SellerVerifyRequest{Ticket: out.Ticket, Code: enrollmentCode(t, out, *now), NewPassword: "TestOnly-Changed2!"}, "192.0.2.1")
	require.Error(t, err)
}

// R-AUTH-02：验证码错误给出专门原因，仍计入登录失败次数。
func TestM104SellerWrongCaptcha_R_AUTH_02(t *testing.T) {
	s, _, _, _ := sellerFixture(t)
	s.captcha = captchaFake{false}
	request := &pb.SellerLoginRequest{Username: "test-only", Password: "TestOnly-Original1!", CaptchaId: "test-only", CaptchaValue: "test-only"}
	for range 5 {
		_, err := s.Login(t.Context(), request, "192.0.2.1")
		require.Equal(t, "INVALID_CAPTCHA", reason(err))
	}
	_, err := s.Login(t.Context(), request, "192.0.2.1")
	require.Equal(t, "LOGIN_RATE_LIMITED", reason(err))
}

// M1-04：图形验证码额度耗尽和缓存异常均拒绝，不绕过认证限流。
func TestM104CaptchaBudget(t *testing.T) {
	s, _, c, _ := sellerFixture(t)
	for range 30 {
		require.NoError(t, s.CaptchaBudget(t.Context(), "192.0.2.1"))
	}
	require.Equal(t, "LOGIN_RATE_LIMITED", reason(s.CaptchaBudget(t.Context(), "192.0.2.1")))
	c.fail = true
	require.Error(t, s.CaptchaBudget(t.Context(), "192.0.2.2"))
}
func TestM104SellerExistingTOTPAndRateLimit(t *testing.T) {
	s, r, _, now := sellerFixture(t)
	r.a.MustChange = false
	secret := "JBSWY3DPEHPK3PXP" // TEST ONLY RFC-style fixture.
	r.a.TOTPCiphertext, _ = r.Secrets().Encrypt(SecretRef{}, []byte(secret))
	out := loginForTest(t, s)
	require.Empty(t, out.EnrollmentUri)
	code, err := totp.GenerateCode(secret, *now)
	require.NoError(t, err)
	_, err = s.Verify(t.Context(), &pb.SellerVerifyRequest{Ticket: out.Ticket, Code: code, NewPassword: "TestOnly-Unexpected3!"}, "192.0.2.1")
	require.Error(t, err)
	success, err := s.Verify(t.Context(), &pb.SellerVerifyRequest{Ticket: out.Ticket, Code: code}, "192.0.2.1")
	require.NoError(t, err)
	p, err := s.Authenticate(t.Context(), "Bearer "+success.AccessToken)
	require.NoError(t, err)
	r.a.Revision++
	_, err = s.Authenticate(t.Context(), "Bearer "+success.AccessToken)
	require.Error(t, err)
	r.a.Revision--
	require.NoError(t, s.Logout(t.Context(), p))
	second := loginForTest(t, s)
	_, err = s.Verify(t.Context(), &pb.SellerVerifyRequest{Ticket: second.Ticket, Code: code}, "192.0.2.1")
	require.Error(t, err)
	*now = now.Add(2 * time.Hour)
	_, err = s.Authenticate(t.Context(), "Bearer "+success.AccessToken)
	require.Error(t, err)
	s, _, _, _ = sellerFixture(t)
	for range 5 {
		_, err = s.Login(t.Context(), &pb.SellerLoginRequest{Username: "test-only", Password: "TestOnly-Wrong1!"}, "192.0.2.1")
		require.Error(t, err)
	}
	_, err = s.Login(t.Context(), &pb.SellerLoginRequest{Username: "test-only", Password: "TestOnly-Original1!"}, "192.0.2.1")
	require.Equal(t, "LOGIN_RATE_LIMITED", reason(err))
}
