package auth

import (
	"crypto/subtle"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"time"
)

func NewTOTP(account string) (string, string, error) {
	k, err := totp.Generate(totp.GenerateOpts{Issuer: "CDN-Go License", AccountName: account, Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	if err != nil {
		return "", "", err
	}
	return k.Secret(), k.URL(), nil
}

// R-AUTH-02：6 位，30 秒，前后一个窗口。 / Six digits, 30 seconds, +/- one window.
func TOTPStep(secret, code string, now time.Time) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	for _, b := range code {
		if b < '0' || b > '9' {
			return 0, false
		}
	}
	for _, delta := range []int64{0, -1, 1} {
		step := now.Unix()/30 + delta
		if step < 0 {
			continue
		}
		expected, err := totp.GenerateCode(secret, time.Unix(step*30, 0))
		if err == nil && subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}
