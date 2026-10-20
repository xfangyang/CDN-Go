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

// MasterFileURLSigner is deliberately independent of CDN_MASTER_KEYS_FILE. / M2-08 数据重加密不撤销未到期文件链接。
func MasterFileURLSigner() (*crypto.FileURLSigner, error) {
	path := os.Getenv("CDN_MASTER_FILE_SIGNING_KEY_FILE")
	if path == "" {
		path = "/opt/cdn-go/conf/keys/file-url.key"
	}
	root, err := crypto.ReadPrivateFile(path, 32)
	if err != nil {
		return nil, err
	}
	defer clear(root)
	return crypto.NewFileURLSigner(root)
}
