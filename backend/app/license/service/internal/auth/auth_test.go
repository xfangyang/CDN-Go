package auth

import (
	"context"
	"github.com/golang-jwt/jwt/v5"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

type storeFake struct {
	m       map[string][]byte
	touched []string
}

func (s *storeFake) Put(_ context.Context, k string, b []byte, _ time.Duration) error {
	s.m[k] = b
	return nil
}
func (s *storeFake) Get(_ context.Context, k string) ([]byte, error) { return s.m[k], nil }
func (s *storeFake) Delete(_ context.Context, k string) error        { delete(s.m, k); return nil }
func (s *storeFake) Take(ctx context.Context, k string) ([]byte, error) {
	b, e := s.Get(ctx, k)
	delete(s.m, k)
	return b, e
}
func (s *storeFake) Attempt(context.Context, string, int64, time.Duration) (int64, error) {
	return 1, nil
}
func (s *storeFake) Once(context.Context, string, time.Duration) (bool, error) { return true, nil }
func (s *storeFake) Touch(_ context.Context, k string, _ time.Duration) error {
	s.touched = append(s.touched, k)
	return nil
}

// M1-04/R-AUTH-01/02：64 位身份、严格受众和算法、过期/撤销、固定 TOTP 窗口。
func TestM104ClaimsAndTOTPSecurity(t *testing.T) {
	now := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	store := &storeFake{m: map[string][]byte{}}
	key := []byte(strings.Repeat("T", 32))
	tokens, err := NewTokens(key, store, func() time.Time { return now })
	require.NoError(t, err)
	_, err = NewTokens(nil, store, time.Now)
	require.Error(t, err)
	token, err := tokens.Issue(t.Context(), 9007199254740993, 5)
	require.NoError(t, err)
	p, err := tokens.Validate(t.Context(), token)
	require.NoError(t, err)
	require.Equal(t, uint64(9007199254740993), p.ID)
	ctx := WithPrincipal(t.Context(), p)
	out, err := FromContext(ctx)
	require.NoError(t, err)
	require.Equal(t, p, out)
	_, err = FromContext(context.Background())
	require.Error(t, err)
	for _, audience := range []string{"cdn-master:admin", "cdn-license:store", ""} {
		claims := Claims{Revision: 5, RegisteredClaims: jwt.RegisteredClaims{Issuer: "cdn-license", Subject: "9007199254740993", Audience: jwt.ClaimStrings{audience}, ID: p.Session, ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour))}}
		wrong, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(key)
		require.NoError(t, err)
		_, err = tokens.Validate(t.Context(), wrong)
		require.Error(t, err)
	}
	_, err = tokens.Validate(t.Context(), token+"changed")
	require.Error(t, err)
	require.NoError(t, tokens.Revoke(t.Context(), p))
	_, err = tokens.Validate(t.Context(), token)
	require.Error(t, err)
	token, err = tokens.Issue(t.Context(), 1, 1)
	require.NoError(t, err)
	// R-LIC-12：使用即续期，超过最长有效期后必须重新登录。
	store.touched = nil
	now = now.Add(2 * time.Hour)
	_, err = tokens.Validate(t.Context(), token)
	require.NoError(t, err)
	require.Len(t, store.touched, 1)
	now = now.Add(SessionMax)
	_, err = tokens.Validate(t.Context(), token)
	require.Error(t, err)
	require.Error(t, tokens.SetLifetime(time.Hour, time.Minute))
	secret, uri, err := NewTOTP("test-only")
	require.NoError(t, err)
	require.NotEmpty(t, uri)
	for _, delta := range []int{-60, -30, 0, 30, 60} {
		code, err := totp.GenerateCode(secret, now.Add(time.Duration(delta)*time.Second))
		require.NoError(t, err)
		_, ok := TOTPStep(secret, code, now)
		require.Equal(t, delta >= -30 && delta <= 30, ok)
	}
	for _, code := range []string{"", "letters", "00000", "0000000"} {
		_, ok := TOTPStep(secret, code, now)
		require.False(t, ok)
	}
}
