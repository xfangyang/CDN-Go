package appconfig

import (
	"cdn-go/pkg/crypto"
	"os"
)

// MasterKeyring never permits plaintext fallback. / 主控秘密缺钥即拒绝。
func MasterKeyring() (*crypto.Keyring, error) {
	path := os.Getenv("CDN_MASTER_KEYS_FILE")
	if path == "" {
		path = "/opt/cdn-go/conf/keys/master-data.json"
	}
	return crypto.LoadKeyringFile(path)
}
