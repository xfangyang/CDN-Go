package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/pkg/password"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"golang.org/x/crypto/bcrypt"
	"math/big"
	"strconv"
	"strings"
	"time"
)

type StoreLoginAccount struct {
	SellerAccount
	Profile *pb.StoreAccount
}
type StoreAccountRepository interface {
	Permissions(context.Context, uint64) ([]string, []string, error)
	Secrets() SecretStore
	StoreAccountByEmail(context.Context, string) (*StoreLoginAccount, error)
	StoreAccountByID(context.Context, uint64) (*StoreLoginAccount, error)
	IssueEmailCode(context.Context, string, string, string, string, time.Time) error
	RegisterStoreAccount(context.Context, string, string, string, time.Time) error
	ResetStorePassword(context.Context, string, string, string, time.Time) error
	SetStoreTOTP(context.Context, uint64, uint64, string) error
}
type StoreAuth struct {
	repo   StoreAccountRepository
	cache  auth.SessionStore
	tokens *auth.Tokens
	now    func() time.Time
}

func NewStoreAuth(r StoreAccountRepository, c auth.SessionStore, t *auth.Tokens, now func() time.Time) *StoreAuth {
	return &StoreAuth{r, c, t, now}
}
func (s *StoreAuth) budget(ctx context.Context, kind, raw string, limit int64, ttl time.Duration) error {
	n, err := s.cache.Attempt(ctx, auth.StoreKey(kind, raw), limit, ttl)
	if err != nil {
		return err
	}
	if n > limit {
		return AdminError("LOGIN_RATE_LIMITED")
	}
	return nil
}
func (s *StoreAuth) SendCode(ctx context.Context, r *pb.StoreEmailRequest, ip string) error {
	if r == nil || ip == "" || (r.Purpose != "REGISTER" && r.Purpose != "RESET_PASSWORD") {
		return AdminError("INVALID_REQUEST")
	}
	email, err := NormalizeEmail(r.Email)
	if err != nil {
		return err
	}
	if err = s.budget(ctx, "email-ip", ip, 30, time.Minute); err != nil {
		return err
	}
	if err = s.budget(ctx, "email-account", email, 10, 15*time.Minute); err != nil {
		return err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	hash, err := bcrypt.GenerateFromPassword([]byte(code), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.repo.IssueEmailCode(ctx, email, r.Purpose, string(hash), code, s.now().UTC())
}
func storePassword(raw string) (string, error) {
	if len(raw) > 72 || password.ValidateComplexity(raw, password.DefaultMinLen) != nil {
		return "", AdminError("PASSWORD_POLICY")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(raw), bcrypt.DefaultCost)
	return string(h), err
}
func (s *StoreAuth) Register(ctx context.Context, r *pb.StoreRegisterRequest, ip string, reset bool) error {
	if r == nil || len(r.Code) != 6 || ip == "" {
		return AdminError("INVALID_REQUEST")
	}
	email, err := NormalizeEmail(r.Email)
	if err != nil {
		return err
	}
	if err = s.budget(ctx, "verify-ip", ip, 30, time.Minute); err != nil {
		return err
	}
	hash, err := storePassword(r.Password)
	if err != nil {
		return err
	}
	if reset {
		return s.repo.ResetStorePassword(ctx, email, r.Code, hash, s.now().UTC())
	}
	return s.repo.RegisterStoreAccount(ctx, email, r.Code, hash, s.now().UTC())
}
func (s *StoreAuth) locked(ctx context.Context, ip, email string) error {
	for _, v := range []string{"ip:" + ip, "account:" + email} {
		raw, err := s.cache.Get(ctx, auth.StoreKey("login-fail", v))
		if err != nil {
			return err
		}
		if len(raw) != 0 {
			n, err := strconv.Atoi(string(raw))
			if err != nil {
				return err
			}
			if n >= 5 {
				return AdminError("LOGIN_RATE_LIMITED")
			}
		}
	}
	return nil
}
func (s *StoreAuth) failed(ctx context.Context, ip, email string) error {
	for _, v := range []string{"ip:" + ip, "account:" + email} {
		if _, err := s.cache.Attempt(ctx, auth.StoreKey("login-fail", v), 5, 15*time.Minute); err != nil {
			return err
		}
	}
	return AdminError("UNAUTHENTICATED")
}
func (s *StoreAuth) Login(ctx context.Context, r *pb.StoreLoginRequest, ip string) (*pb.StoreSession, error) {
	if r == nil || ip == "" || len(r.Password) > 128 || r.Password == "" {
		return nil, AdminError("INVALID_REQUEST")
	}
	email, err := NormalizeEmail(r.Email)
	if err != nil {
		return nil, err
	}
	if err = s.locked(ctx, ip, email); err != nil {
		return nil, err
	}
	a, err := s.repo.StoreAccountByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if a == nil || !a.Enabled || a.Kind != "STORE" || a.Profile.EmailVerifiedAt == nil || bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(r.Password)) != nil {
		return nil, s.failed(ctx, ip, email)
	}
	if r.Code != "" {
		return nil, AdminError("INVALID_REQUEST")
	}
	if a.TOTPCiphertext != "" {
		ticket, err := auth.RandomToken()
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(loginTicket{ID: a.ID, Revision: a.Revision, IP: ip})
		if err != nil {
			return nil, err
		}
		if err = s.cache.Put(ctx, auth.StoreKey("ticket", ticket), raw, 5*time.Minute); err != nil {
			return nil, err
		}
		return &pb.StoreSession{Ticket: ticket}, nil
	}
	token, err := s.tokens.Issue(ctx, a.ID, a.Revision)
	if err != nil {
		return nil, err
	}
	for _, v := range []string{"ip:" + ip, "account:" + email} {
		if err = s.cache.Delete(ctx, auth.StoreKey("login-fail", v)); err != nil {
			return nil, err
		}
	}
	return &pb.StoreSession{AccessToken: token}, nil
}
func (s *StoreAuth) verifyTOTP(ctx context.Context, a *StoreLoginAccount, code string) error {
	secret, err := s.repo.Secrets().Decrypt(SecretRef{Purpose: AccountTOTP, ID: a.ID}, a.TOTPCiphertext)
	if err != nil {
		return err
	}
	defer clear(secret)
	step, ok := auth.TOTPStep(string(secret), code, s.now())
	if !ok {
		return AdminError("UNAUTHENTICATED")
	}
	used, err := s.cache.Once(ctx, auth.StoreKey("totp-used", fmt.Sprint(a.ID)+":"+fmt.Sprint(step)), 90*time.Second)
	if err != nil {
		return err
	}
	if !used {
		return AdminError("UNAUTHENTICATED")
	}
	return nil
}
func (s *StoreAuth) Verify(ctx context.Context, r *pb.StoreVerifyRequest, ip string) (*pb.StoreSession, error) {
	if r == nil || len(r.Ticket) != 43 || ip == "" {
		return nil, AdminError("INVALID_REQUEST")
	}
	key := auth.StoreKey("ticket", r.Ticket)
	raw, err := s.cache.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	var ticket loginTicket
	if len(raw) == 0 || json.Unmarshal(raw, &ticket) != nil || ticket.IP != ip {
		return nil, AdminError("UNAUTHENTICATED")
	}
	n, err := s.cache.Attempt(ctx, key+":attempts", 5, 5*time.Minute)
	if err != nil {
		return nil, err
	}
	if n > 5 {
		return nil, AdminError("UNAUTHENTICATED")
	}
	a, err := s.repo.StoreAccountByID(ctx, ticket.ID)
	if err != nil {
		return nil, err
	}
	if a == nil || a.Kind != "STORE" || !a.Enabled || a.Revision != ticket.Revision || a.TOTPCiphertext == "" {
		return nil, AdminError("UNAUTHENTICATED")
	}
	if err = s.locked(ctx, ip, a.Profile.Email); err != nil {
		return nil, err
	}
	if err = s.verifyTOTP(ctx, a, r.Code); err != nil {
		if kerrors.Code(err) != 401 {
			return nil, err
		}
		return nil, s.failed(ctx, ip, a.Profile.Email)
	}
	taken, err := s.cache.Take(ctx, key)
	if err != nil {
		return nil, err
	}
	if len(taken) == 0 {
		return nil, AdminError("UNAUTHENTICATED")
	}
	token, err := s.tokens.Issue(ctx, a.ID, a.Revision)
	if err != nil {
		return nil, err
	}
	for _, v := range []string{"ip:" + ip, "account:" + a.Profile.Email} {
		if err = s.cache.Delete(ctx, auth.StoreKey("login-fail", v)); err != nil {
			return nil, err
		}
	}
	return &pb.StoreSession{AccessToken: token}, nil
}
func (s *StoreAuth) Authenticate(ctx context.Context, header string) (auth.Principal, StoreIdentity, error) {
	if !strings.HasPrefix(header, "Bearer ") {
		return auth.Principal{}, StoreIdentity{}, AdminError("UNAUTHENTICATED")
	}
	p, err := s.tokens.Validate(ctx, strings.TrimPrefix(header, "Bearer "))
	if err != nil {
		return p, StoreIdentity{}, err
	}
	a, err := s.repo.StoreAccountByID(ctx, p.ID)
	if err != nil {
		return p, StoreIdentity{}, err
	}
	if a == nil || a.Kind != "STORE" || !a.Enabled || a.Revision != p.Revision || a.Profile.EmailVerifiedAt == nil {
		return p, StoreIdentity{}, AdminError("UNAUTHENTICATED")
	}
	return p, StoreIdentity{AccountID: p.ID, CustomerID: a.Profile.CustomerId}, nil
}
func (s *StoreAuth) Profile(ctx context.Context, who StoreIdentity) (*pb.StoreAccount, error) {
	a, err := s.repo.StoreAccountByID(ctx, who.AccountID)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, AdminError("UNAUTHENTICATED")
	}
	return a.Profile, nil
}
func (s *StoreAuth) Logout(ctx context.Context, p auth.Principal) error {
	return s.tokens.Revoke(ctx, p)
}
func (s *StoreAuth) Roles(ctx context.Context, id uint64) ([]string, []string, error) {
	return s.repo.Permissions(ctx, id)
}
func (s *StoreAuth) Enroll(ctx context.Context, who StoreIdentity) (*pb.StoreEnrollment, error) {
	a, err := s.repo.StoreAccountByID(ctx, who.AccountID)
	if err != nil {
		return nil, err
	}
	if a == nil || a.TOTPCiphertext != "" {
		return nil, AdminError("RESOURCE_CONFLICT")
	}
	secret, uri, err := auth.NewTOTP(a.Profile.Email)
	if err != nil {
		return nil, err
	}
	cipher, err := s.repo.Secrets().Encrypt(SecretRef{Purpose: AccountTOTP, ID: a.ID}, []byte(secret))
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(struct {
		Revision uint64
		Cipher   string
	}{a.Revision, cipher})
	if err != nil {
		return nil, err
	}
	if err = s.cache.Put(ctx, auth.StoreKey("totp-enrollment", fmt.Sprint(a.ID)), raw, 5*time.Minute); err != nil {
		return nil, err
	}
	return &pb.StoreEnrollment{EnrollmentUri: uri}, nil
}
func (s *StoreAuth) SetTOTP(ctx context.Context, who StoreIdentity, r *pb.StoreTOTPRequest) error {
	if r == nil || len(r.Password) > 128 {
		return AdminError("INVALID_REQUEST")
	}
	if err := s.budget(ctx, "totp-attempt", fmt.Sprint(who.AccountID), 5, 5*time.Minute); err != nil {
		return err
	}
	a, err := s.repo.StoreAccountByID(ctx, who.AccountID)
	if err != nil {
		return err
	}
	if a == nil || bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(r.Password)) != nil {
		return AdminError("UNAUTHENTICATED")
	}
	cipher := ""
	if r.Enabled {
		if a.TOTPCiphertext != "" {
			return AdminError("RESOURCE_CONFLICT")
		}
		raw, err := s.cache.Get(ctx, auth.StoreKey("totp-enrollment", fmt.Sprint(a.ID)))
		if err != nil {
			return err
		}
		var pending struct {
			Revision uint64
			Cipher   string
		}
		if len(raw) == 0 || json.Unmarshal(raw, &pending) != nil || pending.Revision != a.Revision {
			return AdminError("UNAUTHENTICATED")
		}
		a.TOTPCiphertext = pending.Cipher
		cipher = pending.Cipher
	} else if a.TOTPCiphertext == "" {
		return AdminError("RESOURCE_CONFLICT")
	}
	if err = s.verifyTOTP(ctx, a, r.Code); err != nil {
		return err
	}
	if err = s.repo.SetStoreTOTP(ctx, a.ID, a.Revision, cipher); err != nil {
		return err
	}
	return s.cache.Delete(ctx, auth.StoreKey("totp-enrollment", fmt.Sprint(a.ID)))
}
