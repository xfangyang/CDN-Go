// Package biz 定义授权中心业务契约，不依赖 Ent 或主控内部包。 / Package biz owns license contracts without persistence dependencies.
package biz

type SecretPurpose string

const (
	InstanceCredential SecretPurpose = "instance-credential"
	AccountTOTP        SecretPurpose = "account-totp"
	SettingSecret      SecretPurpose = "setting-secret"
	OutboxPayload      SecretPurpose = "outbox-payload"
)

// SecretRef 将密文绑定到用途和 bigint 归属，禁止跨记录搬用。 / Bind ciphertext to a purpose and bigint owner.
type SecretRef struct {
	Purpose SecretPurpose
	ID      uint64
}
