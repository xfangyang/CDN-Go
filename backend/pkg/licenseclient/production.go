//go:build !development || production

package licenseclient

import "os"

const allowHTTP = false

func machineReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
