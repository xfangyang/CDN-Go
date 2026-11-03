package state

import (
	"errors"
	"os"
	"path/filepath"
)

// SafePath rejects every existing symlink component, including parent directories.
func SafePath(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return ErrState
	}
	for p := path; p != "/"; p = filepath.Dir(p) {
		info, e := os.Lstat(p)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ErrState
		}
	}
	return nil
}
func PrivateDirectory(path string) error {
	if e := SafePath(path); e != nil {
		return e
	}
	if e := os.MkdirAll(path, 0700); e != nil {
		return e
	}
	info, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 {
		return ErrState
	}
	return nil
}
func AtomicWrite(path string, raw []byte) (err error) {
	if err = SafePath(path); err != nil {
		return err
	}
	if info, e := os.Lstat(path); e == nil && (!info.Mode().IsRegular() || info.Mode().Perm() != 0600) {
		return ErrState
	} else if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	parent := filepath.Dir(path)
	if err = PrivateDirectory(parent); err != nil {
		return err
	}
	f, err := os.CreateTemp(parent, ".monitor-")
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
	if _, err = f.Write(raw); err != nil {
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
	dir, e := os.Open(parent)
	if e != nil {
		return e
	}
	return errors.Join(dir.Sync(), dir.Close())
}
