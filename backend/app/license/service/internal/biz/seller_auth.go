package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/pkg/password"
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"strconv"
	"strings"
	"time"
)

type SellerAccount struct {
	ID, Revision                           uint64
	Username, PasswordHash, TOTPCiphertext string
	Enabled, MustChange                    bool
	Kind                                   string
}
type AccountRepository interface {
	AccountByName(context.Context, string) (*SellerAccount, error)
	AccountByID(context.Context, uint64) (*SellerAccount, error)
	CompleteSetup(context.Context, *SellerAccount, string, string) error
	Secrets() SecretStore
	Permissions(context.Context, uint64) ([]string, []string, error)
}
type LoginCaptcha interface {
	Verify(context.Context, string, string) (bool, error)
}
type SellerAuth struct {
	repo    AccountRepository
	cache   auth.SessionStore
	tokens  *auth.Tokens
	captcha LoginCaptcha
	now     func() time.Time
}

func NewSellerAuth(r AccountRepository, c auth.SessionStore, t *auth.Tokens, cap LoginCaptcha, now func() time.Time) *SellerAuth {
	return &SellerAuth{r, c, t, cap, now}
}

type loginTicket struct {
	ID, Revision uint64
	Secret       string
	IP           string
}

func (s *SellerAuth) Login(ctx context.Context, r *pb.SellerLoginRequest, ip string) (*pb.SellerLoginResponse, error) {
	if r == nil || len(r.Username) > 200 || r.Username == "" || len(r.Password) > 128 || r.Password == "" || ip == "" {
		return nil, AdminError("INVALID_REQUEST")
	}
	if err := s.checkLocked(ctx, ip, r.Username); err != nil {
		return nil, err
	}
	ok, err := s.captcha.Verify(ctx, r.CaptchaId, r.CaptchaValue)
	if err != nil {
		return nil, err
	}
	if !ok {
		// 仍计入失败次数；验证码在查账号之前校验，单独提示不会泄露账号是否存在。
		if err := s.countFailure(ctx, ip, r.Username); err != nil {
			return nil, err
		}
		return nil, AdminError("INVALID_CAPTCHA")
	}
	account, err := s.repo.AccountByName(ctx, r.Username)
	if err != nil {
		return nil, err
	}
	if account == nil || account.Kind != "SELLER" || !account.Enabled || bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(r.Password)) != nil {
		return nil, s.failed(ctx, ip, r.Username)
	}
	ticket := loginTicket{ID: account.ID, Revision: account.Revision, IP: ip}
	uri := ""
	if account.TOTPCiphertext == "" {
		secret, u, err := auth.NewTOTP(account.Username)
		if err != nil {
			return nil, err
		}
		ticket.Secret, err = s.repo.Secrets().Encrypt(SecretRef{Purpose: AccountTOTP, ID: account.ID}, []byte(secret))
		if err != nil {
			return nil, err
		}
		uri = u
	}
	raw, err := json.Marshal(ticket)
	if err != nil {
		return nil, err
	}
	id, err := auth.RandomToken()
	if err != nil {
		return nil, err
	}
	if err = s.cache.Put(ctx, auth.Key("ticket", id), raw, 5*time.Minute); err != nil {
		return nil, err
	}
	return &pb.SellerLoginResponse{Ticket: id, EnrollmentUri: uri, MustChangePassword: account.MustChange}, nil
}
func (s *SellerAuth) checkLocked(ctx context.Context, ip, name string) error {
	for _, v := range []string{"ip:" + ip, "account:" + name} {
		b, err := s.cache.Get(ctx, auth.Key("login-fail", v))
		if err != nil {
			return err
		}
		if len(b) == 0 {
			continue
		}
		n, err := strconv.Atoi(string(b))
		if err != nil {
			return fmt.Errorf("invalid login failure counter")
		}
		if n >= 5 {
			return AdminError("LOGIN_RATE_LIMITED")
		}
	}
	return nil
}

// M1-04/7.4：验证码生成也限流，不因缺少会话而省略。 / Rate limit anonymous captcha generation by trusted source IP.
func (s *SellerAuth) CaptchaBudget(ctx context.Context, ip string) error {
	if ip == "" {
		return AdminError("INVALID_REQUEST")
	}
	n, err := s.cache.Attempt(ctx, auth.Key("captcha-rate", ip), 30, time.Minute)
	if err != nil {
		return err
	}
	if n > 30 {
		return AdminError("LOGIN_RATE_LIMITED")
	}
	return nil
}
func (s *SellerAuth) failed(ctx context.Context, ip, name string) error {
	if err := s.countFailure(ctx, ip, name); err != nil {
		return err
	}
	return AdminError("UNAUTHENTICATED")
}
func (s *SellerAuth) countFailure(ctx context.Context, ip, name string) error {
	for _, v := range []string{"ip:" + ip, "account:" + name} {
		if _, err := s.cache.Attempt(ctx, auth.Key("login-fail", v), 5, 15*time.Minute); err != nil {
			return err
		}
	}
	return nil
}

// R-AUTH-02/05：五分钟、最多五次的受限票据，改密及 TOTP 完成后才签发正式会话。
func (s *SellerAuth) Verify(ctx context.Context, r *pb.SellerVerifyRequest, ip string) (*pb.SellerLoginResponse, error) {
	if r == nil || len(r.Ticket) != 43 {
		return nil, AdminError("INVALID_REQUEST")
	}
	key := auth.Key("ticket", r.Ticket)
	raw, err := s.cache.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, AdminError("UNAUTHENTICATED")
	}
	n, err := s.cache.Attempt(ctx, key+":attempts", 5, 5*time.Minute)
	if err != nil {
		return nil, err
	}
	if n > 5 {
		return nil, AdminError("UNAUTHENTICATED")
	}
	var ticket loginTicket
	if err = json.Unmarshal(raw, &ticket); err != nil {
		return nil, err
	}
	if ticket.IP != ip {
		return nil, AdminError("UNAUTHENTICATED")
	}
	account, err := s.repo.AccountByID(ctx, ticket.ID)
	if err != nil {
		return nil, err
	}
	if account == nil || !account.Enabled || account.Kind != "SELLER" || account.Revision != ticket.Revision {
		return nil, AdminError("UNAUTHENTICATED")
	}
	if err = s.checkLocked(ctx, ip, account.Username); err != nil {
		return nil, err
	}
	hash := ""
	cipher := account.TOTPCiphertext
	if account.MustChange {
		if err = password.ValidateComplexity(r.NewPassword, password.DefaultMinLen); err != nil || len(r.NewPassword) > 72 {
			return nil, AdminError("PASSWORD_POLICY")
		}
		if bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(r.NewPassword)) == nil {
			return nil, AdminError("PASSWORD_UNCHANGED")
		}
		encoded, err := bcrypt.GenerateFromPassword([]byte(r.NewPassword), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		hash = string(encoded)
	} else if r.NewPassword != "" {
		return nil, AdminError("INVALID_REQUEST")
	}
	if cipher == "" {
		cipher = ticket.Secret
	}
	secret, err := s.repo.Secrets().Decrypt(SecretRef{Purpose: AccountTOTP, ID: account.ID}, cipher)
	if err != nil {
		return nil, err
	}
	defer clear(secret)
	step, ok := auth.TOTPStep(string(secret), r.Code, s.now())
	if !ok {
		return nil, s.failed(ctx, ip, account.Username)
	}
	accepted, err := s.cache.Once(ctx, auth.Key("totp-used", fmt.Sprint(account.ID)+":"+fmt.Sprint(step)), 90*time.Second)
	if err != nil {
		return nil, err
	}
	if !accepted {
		return nil, AdminError("UNAUTHENTICATED")
	}
	consumed, err := s.cache.Take(ctx, key)
	if err != nil {
		return nil, err
	}
	if len(consumed) == 0 {
		return nil, AdminError("UNAUTHENTICATED")
	}
	if hash != "" || account.TOTPCiphertext == "" {
		if err = s.repo.CompleteSetup(ctx, account, hash, cipher); err != nil {
			return nil, err
		}
		account.Revision++
	}
	token, err := s.tokens.Issue(ctx, account.ID, account.Revision)
	if err != nil {
		return nil, err
	}
	for _, v := range []string{"ip:" + ip, "account:" + account.Username} {
		if err = s.cache.Delete(ctx, auth.Key("login-fail", v)); err != nil {
			return nil, err
		}
	}
	return &pb.SellerLoginResponse{AccessToken: token}, nil
}
func (s *SellerAuth) Authenticate(ctx context.Context, header string) (auth.Principal, error) {
	if !strings.HasPrefix(header, "Bearer ") {
		return auth.Principal{}, AdminError("UNAUTHENTICATED")
	}
	p, err := s.tokens.Validate(ctx, strings.TrimPrefix(header, "Bearer "))
	if err != nil {
		return p, err
	}
	a, err := s.repo.AccountByID(ctx, p.ID)
	if err != nil {
		return p, err
	}
	if a == nil || a.Kind != "SELLER" || !a.Enabled || a.MustChange || a.TOTPCiphertext == "" || a.Revision != p.Revision {
		return auth.Principal{}, AdminError("UNAUTHENTICATED")
	}
	return p, nil
}
func (s *SellerAuth) Profile(ctx context.Context, p auth.Principal) (*pb.SellerProfile, error) {
	a, err := s.repo.AccountByID(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, AdminError("UNAUTHENTICATED")
	}
	permissions, _, err := s.repo.Permissions(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return &pb.SellerProfile{Id: a.ID, Username: a.Username, Permissions: permissions}, nil
}
func (s *SellerAuth) Logout(ctx context.Context, p auth.Principal) error {
	return s.tokens.Revoke(ctx, p)
}

func (s *SellerAuth) Roles(ctx context.Context, id uint64) ([]string, []string, error) {
	return s.repo.Permissions(ctx, id)
}
