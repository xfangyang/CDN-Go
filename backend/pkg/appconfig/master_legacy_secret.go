package appconfig

import (
	"cdn-go/pkg/crypto"
	"fmt"
	"os"
	"strings"
)

// LegacyMasterTOTP is used only by the startup conversion, never by normal reads/writes.
func LegacyMasterTOTP(value string) (string, error) {
	if !strings.HasPrefix(value, crypto.EncryptedPrefix) {
		return value, nil
	}
	key := os.Getenv("CDN_GO_CRYPTO_KEY")
	if key == "" {
		return "", fmt.Errorf("legacy TOTP conversion requires the previous encryption key")
	}
	decoder, err := crypto.NewEncryptor(key)
	if err != nil {
		return "", fmt.Errorf("legacy TOTP key is invalid")
	}
	plain, err := decoder.Decrypt(value)
	if err != nil {
		return "", fmt.Errorf("legacy TOTP conversion failed")
	}
	return plain, nil
}
