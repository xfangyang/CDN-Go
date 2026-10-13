package appconfig

import (
	"cdn-go/pkg/crypto"
	"os"
)

// LicenseKeyring 读取明确的私有文件；环境只包含路径，不包含密钥材料。 / The environment selects a private file without carrying key material.
func LicenseKeyring() (*crypto.Keyring, error) {
	path := os.Getenv("CDN_LICENSE_KEYS_FILE")
	if path == "" {
		path = "/opt/cdn-go/conf/keys/license-data.json"
	}
	return crypto.LoadKeyringFile(path)
}
