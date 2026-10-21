package agentproto

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	HeaderNodeID      = "X-Node-Id"
	HeaderTimestamp   = "X-Timestamp"
	HeaderNonce       = "X-Nonce"
	HeaderSignature   = "X-Signature"
	CredentialBytes   = 32
	MaxBodyBytes      = 1 << 20
	ClockSkew         = 300 * time.Second
	NonceRetention    = 10 * time.Minute
	HeartbeatInterval = 15 * time.Second
	OfflineAfter      = 60 * time.Second
	PollWait          = 25 * time.Second
)

var (
	ErrInvalid       = errors.New("AGENT_INVALID_REQUEST")
	ErrSignature     = errors.New("AGENT_AUTHENTICATION_FAILED")
	ErrTimestamp     = errors.New("AGENT_TIMESTAMP_INVALID")
	ErrReplay        = errors.New("AGENT_NONCE_REPLAYED")
	ErrNonceStore    = errors.New("AGENT_NONCE_UNAVAILABLE")
	noncePattern     = regexp.MustCompile(`^[0-9a-f]{32}$`)
	signaturePattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	decimalPattern   = regexp.MustCompile(`^[1-9][0-9]*$`)
)

type Request struct {
	Method, Path, Timestamp, Nonce, Signature string
	NodeID                                    uint64
	Body                                      []byte
}
type NonceStore interface {
	Claim(context.Context, uint64, string, time.Duration) (bool, error)
}

func ParseID(raw string) (uint64, error) {
	if !decimalPattern.MatchString(raw) {
		return 0, ErrInvalid
	}
	id, err := strconv.ParseUint(raw, 10, 63)
	if err != nil || id == 0 {
		return 0, ErrInvalid
	}
	return id, nil
}
func NewNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate agent nonce: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// SigningInput preserves the five-line §10.4 protocol; PATH is EscapedPath, not the query. / 保留原始正文。
func SigningInput(r Request) ([]byte, error) {
	if r.NodeID == 0 || r.NodeID > math.MaxInt64 || len(r.Body) > MaxBodyBytes || !noncePattern.MatchString(r.Nonce) || (r.Method != "GET" && r.Method != "POST" && r.Method != "HEAD") {
		return nil, ErrInvalid
	}
	u, err := url.ParseRequestURI(r.Path)
	if err != nil || !strings.HasPrefix(r.Path, "/agent/v1/") || u.IsAbs() || u.EscapedPath() != r.Path || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(r.Path, "?#\r\n") {
		return nil, ErrInvalid
	}
	if !decimalPattern.MatchString(r.Timestamp) {
		return nil, ErrTimestamp
	}
	stamp, err := strconv.ParseInt(r.Timestamp, 10, 64)
	if err != nil || stamp <= 0 {
		return nil, ErrTimestamp
	}
	digest := sha256.Sum256(r.Body)
	return []byte(r.Method + "\n" + r.Path + "\n" + r.Timestamp + "\n" + r.Nonce + "\n" + hex.EncodeToString(digest[:])), nil
}
func Sign(r Request, credential []byte) (string, error) {
	if len(credential) != CredentialBytes {
		return "", ErrSignature
	}
	input, err := SigningInput(r)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, credential)
	mac.Write(input)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// Verify reserves a nonce only after signature and inclusive 300-second checks. / Redis 故障关闭。
func Verify(ctx context.Context, r Request, credential []byte, now time.Time, store NonceStore) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	expected, err := Sign(r, credential)
	if err != nil {
		return err
	}
	if !signaturePattern.MatchString(r.Signature) || !hmac.Equal([]byte(expected), []byte(r.Signature)) {
		return ErrSignature
	}
	stamp, _ := strconv.ParseInt(r.Timestamp, 10, 64)
	current := now.Unix()
	skew := int64(ClockSkew / time.Second)
	if current <= 0 || (stamp > current && stamp-current > skew) || (stamp <= current && current-stamp > skew) {
		return ErrTimestamp
	}
	if store == nil {
		return ErrNonceStore
	}
	claimed, err := store.Claim(ctx, r.NodeID, r.Nonce, NonceRetention)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNonceStore, err)
	}
	if !claimed {
		return ErrReplay
	}
	return nil
}
