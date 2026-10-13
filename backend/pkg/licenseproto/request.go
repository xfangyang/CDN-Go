package licenseproto

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	HeaderDeployment = "X-License-Deployment"
	HeaderTimestamp  = "X-Timestamp"
	HeaderNonce      = "X-Nonce"
	HeaderSignature  = "X-Signature"
	RequestClockSkew = 300 * time.Second
	NonceRetention   = 10 * time.Minute
	CredentialBytes  = 32
)

var (
	methodPattern = regexp.MustCompile(`^[A-Z]+$`)
	noncePattern  = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// RequestSignature 包含实际方法、转义路径、原始正文和四个认证头。 / RequestSignature uses the actual method, escaped path, raw body and auth headers.
type RequestSignature struct {
	Method     string
	Path       string
	Body       []byte
	Deployment string
	Timestamp  string
	Nonce      string
	Signature  string
}

// NonceStore 必须原子地占用服务内 deployment/nonce（Redis SET NX EX），失败时关闭。 / NonceStore atomically reserves a service-scoped deployment/nonce pair.
type NonceStore interface {
	Claim(ctx context.Context, deployment, nonce string, ttl time.Duration) (bool, error)
}

// NewNonce 生成 128 位随机 nonce。 / NewNonce returns a random 128-bit nonce.
func NewNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate license nonce: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// RequestSigningInput 按 §10.4 构造五行输入，不插入 QUERY 行或结尾换行。 / RequestSigningInput implements the five-line protocol without QUERY.
func RequestSigningInput(r RequestSignature) ([]byte, error) {
	if !methodPattern.MatchString(r.Method) || !validUUID(r.Deployment) || !noncePattern.MatchString(r.Nonce) || len(r.Body) > MaxDocumentBytes {
		return nil, ErrInvalid
	}
	// The API supplies EscapedPath, never RequestURI or a decoded route template. / 使用实际转义路径，不用路由模板。
	u, err := url.ParseRequestURI(r.Path)
	if err != nil || !strings.HasPrefix(r.Path, "/") || strings.HasPrefix(r.Path, "//") || u.IsAbs() || u.EscapedPath() != r.Path || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(r.Path, "?#\r\n") {
		return nil, ErrInvalid
	}
	if _, err := requestTimestamp(r.Timestamp); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(r.Body)
	return []byte(r.Method + "\n" + r.Path + "\n" + r.Timestamp + "\n" + r.Nonce + "\n" + hex.EncodeToString(digest[:])), nil
}

func requestTimestamp(s string) (int64, error) {
	if !decimalPattern.MatchString(s) {
		return 0, ErrTimestamp
	}
	value, err := strconv.ParseInt(s, 10, 64)
	if err != nil || value <= 0 {
		return 0, ErrTimestamp
	}
	return value, nil
}

// SignRequest 使用原始的 32 字节实例凭据，不使用凭据的存储哈希。 / SignRequest uses raw credential bytes, not their stored hash.
func SignRequest(r RequestSignature, credential []byte) (string, error) {
	if len(credential) != CredentialBytes {
		return "", ErrKey
	}
	input, err := RequestSigningInput(r)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, credential)
	mac.Write(input)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// VerifyRequest 依次检查身份/格式、签名、时间差，再占用 nonce。 / VerifyRequest claims a nonce only after identity, signature and time checks.
// expectedDeployment 和 credential 必须来自同一条可信绑定；随后业务错误也不释放 nonce。 / Both identity and credential must come from one trusted binding; later business failures do not release the nonce.
func VerifyRequest(ctx context.Context, r RequestSignature, expectedDeployment string, credential []byte, now time.Time, store NonceStore) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.Deployment != expectedDeployment {
		return ErrSignature
	}
	expected, err := SignRequest(r, credential)
	if err != nil {
		return err
	}
	if !hashPattern.MatchString(r.Signature) || !hmac.Equal([]byte(expected), []byte(r.Signature)) {
		return ErrSignature
	}
	// Unix integer seconds match the wire precision and avoid duration overflow. / 按协议秒精度比较，避免 Duration 溢出。
	stamp, err := requestTimestamp(r.Timestamp)
	if err != nil {
		return err
	}
	current := now.Unix()
	skewSeconds := int64(RequestClockSkew / time.Second)
	if current <= 0 || (stamp > current && stamp-current > skewSeconds) || (stamp <= current && current-stamp > skewSeconds) {
		return ErrTimestamp
	}
	if store == nil {
		return ErrNonceStore
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	claimed, err := store.Claim(ctx, expectedDeployment, r.Nonce, NonceRetention)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNonceStore, err)
	}
	if !claimed {
		return ErrReplay
	}
	return nil
}
