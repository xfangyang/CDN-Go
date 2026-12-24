// Package ownership records resources created by this installation. / U-049.
package ownership

import (
	"bytes"
	"cdn-go/pkg/crypto"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const Environment = "CDN_NODE_OWNERSHIP_FILE"

type Entry struct {
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
	Retain bool   `json:"retain"`
	Target string `json:"target,omitempty"`
}

// Record is inert for native fixtures that have no installation journal. Only
// the writer calls it; it never adopts files merely discovered in a directory.
func Record(path string, directory, retain bool) error {
	return record(path, directory, retain, false)
}

func RecordLink(path string) error { return record(path, false, true, true) }

func record(path string, directory, retain, link bool) error {
	journal := os.Getenv(Environment)
	if journal == "" || path == journal || path == journal+".lock" {
		return nil
	}
	if !filepath.IsAbs(journal) || filepath.Clean(journal) != journal {
		return fmt.Errorf("NODE_OWNERSHIP_PATH_INVALID")
	}
	return Update(journal, func(value map[string]json.RawMessage) error {
		info, e := os.Lstat(path)
		if e != nil {
			return e
		}
		if (!link && info.Mode()&os.ModeSymlink != 0) || directory != info.IsDir() || (!directory && !link && !info.Mode().IsRegular()) {
			return fmt.Errorf("NODE_OWNERSHIP_RESOURCE_INVALID")
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return fmt.Errorf("NODE_OWNERSHIP_STAT_INVALID")
		}
		field := "files"
		if directory {
			field = "directories"
		}
		entries := map[string]json.RawMessage{}
		if raw := value[field]; len(raw) > 0 {
			if e = json.Unmarshal(raw, &entries); e != nil {
				return e
			}
		}
		entry := Entry{Device: uint64(stat.Dev), Inode: uint64(stat.Ino), Retain: retain}
		if link {
			entry.Target, e = os.Readlink(path)
			if e != nil {
				return e
			}
		}
		raw, e := json.Marshal(entry)
		if e != nil {
			return e
		}
		entries[path] = raw
		value[field], e = json.Marshal(entries)
		return e
	})
}

// Update locks the same sidecar used by Python, preserves unrelated fields and
// fsyncs the replacement. It does not use state.AtomicWrite (which calls Record).
func Update(journal string, change func(map[string]json.RawMessage) error) (err error) {
	lock := journal + ".lock"
	if info, e := os.Lstat(lock); e == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != 0 {
			return fmt.Errorf("NODE_OWNERSHIP_LOCK_INVALID")
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	f, e := os.OpenFile(lock, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); e != nil {
		return e
	}
	defer func() { err = errors.Join(err, syscall.Flock(int(f.Fd()), syscall.LOCK_UN)) }()
	raw, e := crypto.ReadPrivateFile(journal, 16<<20)
	if e != nil {
		return e
	}
	value := map[string]json.RawMessage{}
	if json.Unmarshal(raw, &value) != nil || string(value["schema"]) != "1" || len(value["owner"]) < 3 {
		return fmt.Errorf("NODE_OWNERSHIP_JOURNAL_INVALID")
	}
	if e = change(value); e != nil {
		return e
	}
	raw, e = json.Marshal(value)
	if e != nil {
		return e
	}
	out, e := os.CreateTemp(filepath.Dir(journal), ".ownership-")
	if e != nil {
		return e
	}
	name := out.Name()
	defer func() {
		if e := os.Remove(name); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}()
	if e = out.Chmod(0600); e == nil {
		_, e = out.Write(raw)
	}
	if e == nil {
		e = out.Sync()
	}
	e = errors.Join(e, out.Close())
	if e != nil {
		return e
	}
	if e = os.Rename(name, journal); e != nil {
		return e
	}
	dir, e := os.Open(filepath.Dir(journal))
	if e != nil {
		return e
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// Rotated follows only the previously recorded inode into a controlled rotated
// filename; it cannot adopt another directory's files or follow a symlink.
func Rotated(path string) error {
	journal := os.Getenv(Environment)
	if journal == "" {
		return nil
	}
	adopted := false
	err := Update(journal, func(value map[string]json.RawMessage) error {
		entries := map[string]json.RawMessage{}
		if json.Unmarshal(value["files"], &entries) != nil {
			return fmt.Errorf("NODE_OWNERSHIP_JOURNAL_INVALID")
		}
		raw, ok := entries[path]
		if !ok {
			return nil
		}
		var old Entry
		if json.Unmarshal(raw, &old) != nil {
			return fmt.Errorf("NODE_OWNERSHIP_JOURNAL_INVALID")
		}
		info, e := os.Lstat(path)
		if e == nil {
			if st, ok := info.Sys().(*syscall.Stat_t); ok && uint64(st.Dev) == old.Device && uint64(st.Ino) == old.Inode {
				return nil
			}
		}
		matches, e := filepath.Glob(path + "-*")
		if e != nil {
			return e
		}
		found := ""
		for _, candidate := range matches {
			info, e := os.Lstat(candidate)
			if e != nil {
				return e
			}
			if !info.Mode().IsRegular() {
				continue
			}
			st, ok := info.Sys().(*syscall.Stat_t)
			if ok && uint64(st.Dev) == old.Device && uint64(st.Ino) == old.Inode {
				found = candidate
				break
			}
		}
		if found == "" {
			return fmt.Errorf("NODE_ROTATED_LOG_NOT_OWNED")
		}
		entries[found] = raw
		delete(entries, path)
		value["files"], e = json.Marshal(entries)
		adopted = true
		return e
	})
	if err != nil || !adopted {
		return err
	}
	return Record(path, false, true)
}

// WriteDeployment permits a root-owned 0755 system configuration directory,
// but refuses an existing file absent from the installation's inode records.
func WriteDeployment(path string, content []byte) (err error) {
	parent := filepath.Dir(path)
	info, e := os.Lstat(parent)
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("NODE_DEPLOYMENT_DIRECTORY_UNSAFE")
	}
	if info, e := os.Lstat(path); e == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("NODE_DEPLOYMENT_FILE_UNSAFE")
		}
		journal := os.Getenv(Environment)
		if journal != "" {
			raw, e := crypto.ReadPrivateFile(journal, 16<<20)
			if e != nil {
				return e
			}
			var value struct {
				Files map[string]Entry `json:"files"`
			}
			if json.Unmarshal(raw, &value) != nil {
				return fmt.Errorf("NODE_OWNERSHIP_JOURNAL_INVALID")
			}
			entry, ok := value.Files[path]
			st, valid := info.Sys().(*syscall.Stat_t)
			if !ok || !valid || entry.Device != uint64(st.Dev) || entry.Inode != uint64(st.Ino) {
				return fmt.Errorf("NODE_DEPLOYMENT_NOT_OWNED")
			}
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if e = replaceFile(path, content, 0600); e != nil {
		return e
	}
	return Record(path, false, false)
}

func replaceFile(path string, content []byte, mode os.FileMode) (err error) {
	parent := filepath.Dir(path)
	out, e := os.CreateTemp(parent, ".cdn-deploy-")
	if e != nil {
		return e
	}
	name := out.Name()
	defer func() {
		if e := os.Remove(name); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}()
	if e = out.Chmod(mode); e == nil {
		_, e = out.Write(content)
	}
	if e == nil {
		e = out.Sync()
	}
	e = errors.Join(e, out.Close())
	if e != nil {
		return e
	}
	if e = os.Rename(name, path); e != nil {
		return e
	}
	dir, e := os.Open(parent)
	if e != nil {
		return e
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// Refresh brings a program this installation already deployed up to the given
// content. A path absent from the journal is left alone, and so is a file that
// replaced the recorded one. A file that already holds exactly this content is
// recorded again: that is a refresh interrupted before the journal write. / R-NODE-07
func Refresh(path string, content []byte, mode os.FileMode) error {
	journal := os.Getenv(Environment)
	if journal == "" {
		return nil
	}
	raw, e := crypto.ReadPrivateFile(journal, 16<<20)
	if e != nil {
		return e
	}
	var value struct {
		Files map[string]Entry `json:"files"`
	}
	if json.Unmarshal(raw, &value) != nil {
		return fmt.Errorf("NODE_OWNERSHIP_JOURNAL_INVALID")
	}
	entry, recorded := value.Files[path]
	if !recorded {
		return nil
	}
	parent, e := os.Lstat(filepath.Dir(path))
	if e != nil || !parent.IsDir() || parent.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("NODE_DEPLOYMENT_DIRECTORY_UNSAFE")
	}
	info, e := os.Lstat(path)
	switch {
	case errors.Is(e, os.ErrNotExist):
	case e != nil:
		return e
	case !info.Mode().IsRegular():
		return fmt.Errorf("NODE_DEPLOYMENT_FILE_UNSAFE")
	default:
		current, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		owned := ok && entry.Device == uint64(st.Dev) && entry.Inode == uint64(st.Ino)
		if bytes.Equal(current, content) && info.Mode().Perm() == mode {
			if owned {
				return nil
			}
			return Record(path, false, false)
		}
		if !owned {
			return fmt.Errorf("NODE_DEPLOYMENT_NOT_OWNED")
		}
	}
	if e = replaceFile(path, content, mode); e != nil {
		return e
	}
	return Record(path, false, false)
}
