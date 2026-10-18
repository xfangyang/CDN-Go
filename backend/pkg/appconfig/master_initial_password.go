package appconfig

import (
	"cdn-go/pkg/password"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MasterInitialPassword never prints the password or replaces an existing file. / 随机密码仅写入私有文件。
func MasterInitialPassword() (_ []byte, err error) {
	path := os.Getenv("CDN_MASTER_INITIAL_ADMIN_FILE")
	if path == "" {
		path = "/opt/cdn-go/conf/initial-admin.txt"
	}
	if info, e := os.Lstat(path); e == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 256 {
			return nil, fmt.Errorf("initial administrator file must be a 0600 regular file")
		}
		raw, e := os.ReadFile(path)
		if e != nil {
			return nil, fmt.Errorf("read initial administrator file")
		}
		defer clear(raw)
		value := []byte(strings.TrimSpace(string(raw)))
		if len(value) > 72 || password.ValidateComplexity(string(value), password.DefaultMinLen) != nil {
			clear(value)
			return nil, fmt.Errorf("initial administrator file contains an invalid password")
		}
		return value, nil
	} else if !errors.Is(e, os.ErrNotExist) {
		return nil, fmt.Errorf("initial administrator file is unavailable")
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, fmt.Errorf("create initial administrator directory")
	}
	raw := make([]byte, 24)
	if _, err = rand.Read(raw); err != nil {
		return nil, fmt.Errorf("generate initial administrator password")
	}
	defer clear(raw)
	pass := []byte("Aa1!" + base64.RawURLEncoding.EncodeToString(raw))
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		clear(pass)
		return nil, fmt.Errorf("create initial administrator file")
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			clear(pass)
			err = errors.Join(err, fmt.Errorf("close initial administrator file"))
		}
	}()
	if _, err = file.Write(append(append([]byte{}, pass...), '\n')); err != nil {
		clear(pass)
		return nil, fmt.Errorf("write initial administrator file")
	}
	if err = file.Sync(); err != nil {
		clear(pass)
		return nil, fmt.Errorf("sync initial administrator file")
	}
	return pass, nil
}
