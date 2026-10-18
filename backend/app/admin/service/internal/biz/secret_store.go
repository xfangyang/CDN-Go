package biz

// SecretStore binds ciphertext to service, purpose and owner. / 显式注入密钥，不降级明文。
type SecretStore interface {
	Seal(string, []byte) (string, error)
	Open(string, string) ([]byte, error)
}
