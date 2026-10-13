package licenseproto

import (
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
)

// SignedGrant 保持签名与授权字段分离。 / SignedGrant keeps the detached signature outside the grant.
type SignedGrant struct {
	Grant     json.RawMessage `json:"grant"`
	Signature string          `json:"signature"`
}

// DecodeSignedGrant 在 HTTP/文件边界拒绝重复的外层键。 / DecodeSignedGrant rejects ambiguous envelope keys at the wire boundary.
func DecodeSignedGrant(raw []byte) (SignedGrant, error) {
	if _, err := strictObject(raw, []string{"grant", "signature"}); err != nil {
		return SignedGrant{}, err
	}
	var signed SignedGrant
	if json.Unmarshal(raw, &signed) != nil {
		return SignedGrant{}, ErrInvalid
	}
	if _, err := DecodeGrant(signed.Grant); err != nil {
		return SignedGrant{}, err
	}
	return signed, nil
}

// SignGrant 仅用独立的授权 Ed25519 密钥签名。 / SignGrant signs with the dedicated license key.
func SignGrant(g Grant, key ed25519.PrivateKey) (SignedGrant, error) {
	if len(key) != ed25519.PrivateKeySize {
		return SignedGrant{}, ErrKey
	}
	derived := ed25519.NewKeyFromSeed(key[:ed25519.SeedSize])
	defer clear(derived)
	if subtle.ConstantTimeCompare(key, derived) != 1 {
		return SignedGrant{}, ErrKey
	}
	raw, err := g.Canonical()
	if err != nil {
		return SignedGrant{}, err
	}
	signature := ed25519.Sign(key, append([]byte(GrantPurpose), raw...))
	return SignedGrant{Grant: raw, Signature: base64.RawURLEncoding.EncodeToString(signature)}, nil
}

// VerifyGrant 验证格式和签名；调用方另核对绑定、状态和时间。 / VerifyGrant does not replace binding or entitlement checks.
func VerifyGrant(s SignedGrant, key ed25519.PublicKey) (Grant, error) {
	if len(key) != ed25519.PublicKeySize {
		return Grant{}, ErrKey
	}
	g, err := DecodeGrant(s.Grant)
	if err != nil {
		return Grant{}, err
	}
	raw, err := g.Canonical()
	if err != nil {
		return Grant{}, err
	}
	sig, err := base64.RawURLEncoding.Strict().DecodeString(s.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize || base64.RawURLEncoding.EncodeToString(sig) != s.Signature || !ed25519.Verify(key, append([]byte(GrantPurpose), raw...), sig) {
		return Grant{}, ErrSignature
	}
	return g, nil
}
