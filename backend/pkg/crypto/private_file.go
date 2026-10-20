package crypto

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// ReadPrivateFile rejects links, broad permissions, oversized files and replacement races. / M2-08 私有材料只从有界 0600 普通文件加载。
func ReadPrivateFile(path string, limit int64) (data []byte, err error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > limit {
		return nil, fmt.Errorf("private material requires a bounded regular 0600 file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("private material is unavailable")
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Mode().Perm() != 0600 {
		return nil, fmt.Errorf("private material changed while opening")
	}
	data, err = io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		clear(data)
		return nil, fmt.Errorf("private material could not be read")
	}
	return data, nil
}
