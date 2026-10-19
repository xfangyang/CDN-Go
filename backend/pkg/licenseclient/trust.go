package licenseclient

import (
	"crypto/ed25519"
	"encoding/base64"
	"strconv"
	"time"
)

// VerificationKey is set with -X at build time; never accept a runtime replacement. / 仅接受构建时授权公钥。
var VerificationKey string

func BuildKey() (ed25519.PublicKey, error) {
	if VerificationKey == "" {
		return nil, nil
	} // Unconfigured builds can run read-only and cannot accept grants.
	key, err := base64.RawURLEncoding.Strict().DecodeString(VerificationKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, &Failure{Reason: "LICENSE_KEY_INVALID"}
	}
	return ed25519.PublicKey(key), nil
}
func fmtTimestamp(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }
