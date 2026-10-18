package biz

import (
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"time"
)

// VerifyMasterTOTP implements R-AUTH-02 independently of HTTP and storage.
func VerifyMasterTOTP(code, secret string, now time.Time) bool {
	valid, err := totp.ValidateCustom(code, secret, now, totp.ValidateOpts{Period: 30, Skew: 1, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	return err == nil && valid
}
