package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"github.com/go-kratos/kratos/v2/errors"
	"github.com/golang-jwt/jwt/v5"
	"strconv"
	"time"
)

const SellerAudience = "cdn-license:seller"
const StoreAudience = "cdn-license:store"

type Claims struct {
	Revision uint64 `json:"revision,string"`
	jwt.RegisteredClaims
}
type SessionStore interface {
	Put(context.Context, string, []byte, time.Duration) error
	Get(context.Context, string) ([]byte, error)
	Delete(context.Context, string) error
	Take(context.Context, string) ([]byte, error)
	Attempt(context.Context, string, int64, time.Duration) (int64, error)
	Once(context.Context, string, time.Duration) (bool, error)
	// Touch extends a key that still exists and never recreates a deleted one.
	// 只给仍存在的会话续期，避免与退出登录竞争时把会话写回来。
	Touch(context.Context, string, time.Duration) error
}

// A session ends after SessionIdle without a request, and at the latest
// SessionMax after sign-in. / 闲置超时与最长有效期。
const (
	SessionIdle = 24 * time.Hour
	SessionMax  = 7 * 24 * time.Hour
)

type Tokens struct {
	key      []byte
	store    SessionStore
	now      func() time.Time
	idle     time.Duration
	max      time.Duration
	audience string
}

func NewTokens(key []byte, s SessionStore, now func() time.Time) (*Tokens, error) {
	if len(key) != 32 || s == nil || now == nil {
		return nil, fmt.Errorf("license session key and store required")
	}
	return &Tokens{append([]byte(nil), key...), s, now, SessionIdle, SessionMax, SellerAudience}, nil
}
func NewStoreTokens(key []byte, s SessionStore, now func() time.Time) (*Tokens, error) {
	t, err := NewTokens(key, s, now)
	if err == nil {
		t.audience = StoreAudience
	}
	return t, err
}

// SetLifetime overrides the idle timeout and the maximum age of new sessions.
func (t *Tokens) SetLifetime(idle, max time.Duration) error {
	if idle <= 0 || max < idle {
		return fmt.Errorf("session lifetime needs 0 < idle <= max")
	}
	t.idle, t.max = idle, max
	return nil
}
func StoreKey(prefix, raw string) string { return namespaceKey(StoreAudience, prefix, raw) }
func RandomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
func Key(prefix, raw string) string {
	return namespaceKey(SellerAudience, prefix, raw)
}
func namespaceKey(audience, prefix, raw string) string {
	h := sha256.Sum256([]byte(raw))
	return audience + ":" + prefix + ":" + hex.EncodeToString(h[:])
}
func (t *Tokens) Issue(ctx context.Context, id, revision uint64) (string, error) {
	sid, err := RandomToken()
	if err != nil {
		return "", err
	}
	now := t.now()
	claims := Claims{Revision: revision, RegisteredClaims: jwt.RegisteredClaims{Issuer: "cdn-license", Subject: strconv.FormatUint(id, 10), Audience: jwt.ClaimStrings{t.audience}, ID: sid, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(t.max))}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.key)
	if err != nil {
		return "", err
	}
	if err = t.store.Put(ctx, namespaceKey(t.audience, "session", sid), []byte(claims.Subject+":"+strconv.FormatUint(revision, 10)), t.idle); err != nil {
		return "", err
	}
	return token, nil
}
func (t *Tokens) Validate(ctx context.Context, raw string) (Principal, error) {
	var c Claims
	token, err := jwt.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return t.key, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("cdn-license"), jwt.WithAudience(t.audience), jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithTimeFunc(t.now))
	if err != nil || !token.Valid || len(c.Audience) != 1 || c.ID == "" || c.Revision == 0 {
		return Principal{}, errors.Unauthorized("UNAUTHENTICATED", "登录凭据无效")
	}
	id, err := strconv.ParseUint(c.Subject, 10, 63)
	if err != nil || id == 0 {
		return Principal{}, errors.Unauthorized("UNAUTHENTICATED", "登录凭据无效")
	}
	value, err := t.store.Get(ctx, namespaceKey(t.audience, "session", c.ID))
	if err != nil {
		return Principal{}, err
	}
	if string(value) != c.Subject+":"+strconv.FormatUint(c.Revision, 10) {
		return Principal{}, errors.Unauthorized("UNAUTHENTICATED", "会话已失效")
	}
	if err = t.store.Touch(ctx, namespaceKey(t.audience, "session", c.ID), t.idle); err != nil {
		return Principal{}, err
	}
	return Principal{id, c.Revision, c.ID}, nil
}
func (t *Tokens) Revoke(ctx context.Context, p Principal) error {
	return t.store.Delete(ctx, namespaceKey(t.audience, "session", p.Session))
}
