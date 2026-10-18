package biz

import (
	"crypto/rand"
	"fmt"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"math/big"
	"net/mail"
	"strings"
	"time"
)

const EmailCodeTTL = 10 * time.Minute
const EmailCodeCooldown = time.Minute
const EmailCodeMaxFailures int32 = 5

func CustomerError(reason string) error {
	code := 400
	switch reason {
	case "NOT_FOUND":
		code = 404
	case "CONFLICT", "CONFLICT_REVISION", "GROUP_IN_USE":
		code = 409
	case "EMAIL_COOLDOWN":
		code = 429
	case "MAIL_UNAVAILABLE":
		code = 503
	case "FORBIDDEN":
		code = 403
	}
	return kerrors.New(code, reason, reason)
}
func NormalizeMasterEmail(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || len(value) > 254 || strings.ContainsAny(value, "\r\n") {
		return "", CustomerError("INVALID_EMAIL")
	}
	return value, nil
}
func NewEmailCode() (string, error) {
	v, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", v.Int64()), nil
}

// FreshEmailCode rejects collisions with still-live previous codes. / 重发不能恢复旧码资格。
func FreshEmailCode(generate func() (string, error), reserved func(string) bool) (string, error) {
	for range 32 {
		code, err := generate()
		if err != nil {
			return "", err
		}
		if ValidEmailCodeFormat(code) && !reserved(code) {
			return code, nil
		}
	}
	return "", CustomerError("CODE_GENERATION_FAILED")
}
func ValidEmailCodeFormat(code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// R-AUTH-03/04, U-026: expiry is exclusive; a correct fifth submission is allowed. / 精确截止与次数边界。
func EmailCodeAvailable(now, expires time.Time, attempts int32, consumed bool) bool {
	return !consumed && attempts >= 0 && attempts < EmailCodeMaxFailures && now.Before(expires)
}
func EmailCooldownActive(now, sent time.Time) bool { return now.Before(sent.Add(EmailCodeCooldown)) }
