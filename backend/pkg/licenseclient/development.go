//go:build development && !production

package licenseclient

import "os"

const allowHTTP = true

// Development-only fake machine files support native regression tests. / 生产构建不接受身份路径替换。
func machineReadFile(path string) ([]byte, error) {
	if root := os.Getenv("CDN_MASTER_TEST_MACHINE_DIR"); root != "" {
		return os.ReadFile(root + path)
	}
	return os.ReadFile(path)
}
