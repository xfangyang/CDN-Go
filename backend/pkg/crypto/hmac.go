package crypto

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// 文件签名的固定用途，变更版本会使旧签名失效 / Fixed, versioned file URL signing purpose.
const fileURLSigningInfo = "cdn-go/file-url-sign/v1"

// SignData 仅为文件 URL 签名，从主密钥派生用途子密钥 / SignData signs file URLs using a purpose-specific HKDF key.
// 未配置主密钥时拒绝签名 / Missing encryption configuration fails closed.
func SignData(data string) (string, error) {
	return GetGlobalEncryptor().signFileURL(data)
}

func (e *Encryptor) signFileURL(data string) (string, error) {
	if e == nil || len(e.key) == 0 {
		return "", fmt.Errorf("global encryptor is not initialized: signing unavailable")
	}
	key, err := hkdf.Key(sha256.New, e.key, nil, fileURLSigningInfo, sha256.Size)
	if err != nil {
		return "", fmt.Errorf("derive file signing key: %w", err)
	}
	defer clear(key)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// VerifyData 恒定时间验证文件 URL 签名 / VerifyData compares file URL signatures in constant time.
func VerifyData(data, signature string) bool {
	expected, err := SignData(data)
	if err != nil {
		return false
	}
	return hmac.Equal([]byte(expected), []byte(signature))
}
