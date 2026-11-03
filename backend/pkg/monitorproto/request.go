// Package monitorproto shares only the monitor wire boundary and authentication.
// Monitor identities, routes, credentials and nonce keys never enter Agent scope.
package monitorproto

import (
	"context"
	"crypto/hmac"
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

	"cdn-go/pkg/agentproto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	HeaderPointID   = "X-Monitor-Id"
	HeaderMonitorID = HeaderPointID
	HeaderTimestamp = "X-Timestamp"
	HeaderNonce     = "X-Nonce"
	HeaderSignature = "X-Signature"
	CredentialBytes = 32
	MaxBodyBytes    = 1 << 20
	ClockSkew       = 300 * time.Second
	NonceRetention  = 10 * time.Minute
	OfflineAfter    = 60 * time.Second
)

var (
	ErrInvalid       = errors.New("MONITOR_INVALID_REQUEST")
	ErrSignature     = errors.New("MONITOR_AUTHENTICATION_FAILED")
	ErrTimestamp     = errors.New("MONITOR_TIMESTAMP_INVALID")
	ErrReplay        = errors.New("MONITOR_NONCE_REPLAYED")
	ErrNonceStore    = errors.New("MONITOR_NONCE_UNAVAILABLE")
	noncePattern     = regexp.MustCompile(`^[0-9a-f]{32}$`)
	signaturePattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	decimalPattern   = regexp.MustCompile(`^[1-9][0-9]*$`)
)

type Request struct {
	Method, Path, Timestamp, Nonce, Signature string
	PointID                                   uint64
	Body                                      []byte
}

type NonceStore interface {
	Claim(context.Context, uint64, string, time.Duration) (bool, error)
}

// NonceKey is separate from every Agent replay key, even for identical numeric IDs.
func NonceKey(pointID uint64, nonce string) string {
	return "cdn:monitor:nonce:" + strconv.FormatUint(pointID, 10) + ":" + nonce
}
func CredentialAAD(pointID uint64) string {
	return "master:monitor-point:" + strconv.FormatUint(pointID, 10) + ":credential"
}
func ParseID(raw string) (uint64, error) {
	id, e := agentproto.ParseID(raw)
	if e != nil {
		return 0, ErrInvalid
	}
	return id, nil
}
func NewNonce() (string, error)        { return agentproto.NewNonce() }
func ValidToken(raw string) bool       { return agentproto.ValidToken(raw) }
func CredentialHash(raw []byte) string { return agentproto.CredentialHash(raw) }

// SigningInput retains the five-line raw-body protocol, restricted to monitor paths.
func SigningInput(r Request) ([]byte, error) {
	if r.PointID == 0 || r.PointID > math.MaxInt64 || len(r.Body) > MaxBodyBytes || !noncePattern.MatchString(r.Nonce) || (r.Method != "GET" && r.Method != "POST" && r.Method != "HEAD") {
		return nil, ErrInvalid
	}
	u, e := url.ParseRequestURI(r.Path)
	if e != nil || !strings.HasPrefix(r.Path, "/monitor/v1/") || u.IsAbs() || u.EscapedPath() != r.Path || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(r.Path, "?#\r\n") {
		return nil, ErrInvalid
	}
	if !decimalPattern.MatchString(r.Timestamp) {
		return nil, ErrTimestamp
	}
	stamp, e := strconv.ParseInt(r.Timestamp, 10, 64)
	if e != nil || stamp <= 0 {
		return nil, ErrTimestamp
	}
	digest := sha256.Sum256(r.Body)
	return []byte(r.Method + "\n" + r.Path + "\n" + r.Timestamp + "\n" + r.Nonce + "\n" + hex.EncodeToString(digest[:])), nil
}
func Sign(r Request, credential []byte) (string, error) {
	if len(credential) != CredentialBytes {
		return "", ErrSignature
	}
	input, e := SigningInput(r)
	if e != nil {
		return "", e
	}
	mac := hmac.New(sha256.New, credential)
	mac.Write(input)
	return hex.EncodeToString(mac.Sum(nil)), nil
}
func Verify(ctx context.Context, r Request, credential []byte, now time.Time, store NonceStore) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	expected, e := Sign(r, credential)
	if e != nil {
		return e
	}
	if !signaturePattern.MatchString(r.Signature) || !hmac.Equal([]byte(expected), []byte(r.Signature)) {
		return ErrSignature
	}
	stamp, _ := strconv.ParseInt(r.Timestamp, 10, 64)
	current, skew := now.Unix(), int64(ClockSkew/time.Second)
	if current <= 0 || (stamp > current && stamp-current > skew) || (stamp <= current && current-stamp > skew) {
		return ErrTimestamp
	}
	if store == nil {
		return ErrNonceStore
	}
	claimed, e := store.Claim(ctx, r.PointID, r.Nonce, NonceRetention)
	if e != nil {
		return fmt.Errorf("%w: %w", ErrNonceStore, e)
	}
	if !claimed {
		return ErrReplay
	}
	return nil
}
func Encode(m proto.Message) ([]byte, error) {
	return (protojson.MarshalOptions{UseProtoNames: true}).Marshal(m)
}
func Decode(raw []byte, m proto.Message) error {
	if len(raw) > MaxBodyBytes {
		return ErrInvalid
	}
	if e := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(raw, m); e != nil {
		return ErrInvalid
	}
	return nil
}
