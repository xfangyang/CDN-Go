package state

import (
	"cdn-go/agent/internal/ownership"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// PrivateDirectory rejects links rather than following an operator-visible state path. / 状态目录只允许 0700。
func PrivateDirectory(path string) error {
	created := []string{}
	for p := path; p != "/"; p = filepath.Dir(p) {
		if _, e := os.Lstat(p); errors.Is(e, os.ErrNotExist) {
			created = append(created, p)
		} else {
			break
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if err = os.MkdirAll(path, 0700); err != nil {
			return err
		}
		info, err = os.Lstat(path)
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
		return fmt.Errorf("AGENT_STATE_DIRECTORY_INVALID")
	}
	for i := len(created) - 1; i >= 0; i-- {
		if e := ownership.Record(created[i], true, true); e != nil {
			return e
		}
	}
	return nil
}

// AtomicWrite syncs bytes, renames within one directory, then syncs the directory. / 崩溃后只见完整文件。
func AtomicWrite(path string, data []byte) (err error) {
	parent := filepath.Dir(path)
	if err = PrivateDirectory(parent); err != nil {
		return err
	}
	if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("AGENT_STATE_FILE_INVALID")
	} else if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	f, err := os.CreateTemp(parent, ".pending-")
	if err != nil {
		return err
	}
	name := f.Name()
	closed := false
	defer func() {
		if !closed {
			err = errors.Join(err, f.Close())
		}
		if e := os.Remove(name); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	err = f.Close()
	closed = true
	if err != nil {
		return err
	}
	if err = os.Rename(name, path); err != nil {
		return err
	}
	directory, err := os.Open(parent)
	if err != nil {
		return err
	}
	if err = errors.Join(directory.Sync(), directory.Close()); err != nil {
		return err
	}
	return ownership.Record(path, false, true)
}
