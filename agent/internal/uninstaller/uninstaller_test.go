package uninstaller

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"cdn-go/agent/internal/ownership"
)

const old = "TEST_ONLY_INSTALLED_VERSION"

type journalFile struct {
	Schema int                        `json:"schema"`
	Owner  string                     `json:"owner"`
	Phase  string                     `json:"phase"`
	Files  map[string]ownership.Entry `json:"files"`
}

// installed lays out what deploy/node/install.py leaves behind.
func installed(t *testing.T) (root, program, journal string) {
	t.Helper()
	root = t.TempDir()
	program, journal = filepath.Join(root, "bin/uninstall.sh"), filepath.Join(root, "install/ownership.json")
	for _, directory := range []string{filepath.Dir(program), filepath.Dir(journal)} {
		must(t, os.Mkdir(directory, 0o700))
	}
	must(t, os.WriteFile(journal, []byte(`{"schema":1,"owner":"TEST_ONLY_OWNER","phase":"INSTALLED","files":{},"directories":{}}`), 0o600))
	must(t, os.WriteFile(program, []byte(old), 0o700))
	t.Setenv(ownership.Environment, journal)
	must(t, ownership.Record(program, false, false))
	return root, program, journal
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	must(t, err)
	return content
}

// recorded reports whether the journal entry names the file now on disk.
func recorded(t *testing.T, journal, program string) bool {
	t.Helper()
	var value journalFile
	must(t, json.Unmarshal(read(t, journal), &value))
	if value.Phase != "INSTALLED" || value.Owner != "TEST_ONLY_OWNER" {
		t.Fatal("unrelated journal fields changed")
	}
	entry, ok := value.Files[program]
	info, err := os.Lstat(program)
	must(t, err)
	st := info.Sys().(*syscall.Stat_t)
	return ok && !entry.Retain && entry.Device == uint64(st.Dev) && entry.Inode == uint64(st.Ino)
}

// R-NODE-07: the deployed program is replaced by this version's and stays owned,
// so it still removes itself and a repair may still rewrite it.
func TestR_NODE_07_ReplacesInstalledUninstaller(t *testing.T) {
	root, program, journal := installed(t)
	must(t, Sync(root))
	if !bytes.Equal(read(t, program), script) || !recorded(t, journal, program) {
		t.Fatal("not replaced or not recorded")
	}
	info, err := os.Lstat(program)
	must(t, err)
	if info.Mode().Perm() != 0o700 {
		t.Fatal(info.Mode())
	}
	before := read(t, journal)
	must(t, Sync(root))
	again, err := os.Lstat(program)
	must(t, err)
	if !os.SameFile(info, again) || !bytes.Equal(before, read(t, journal)) {
		t.Fatal("an up to date program was rewritten")
	}
}

// R-NODE-07: stopping between the replacement and the journal write must not leave
// a program that neither uninstall nor repair accepts.
func TestR_NODE_07_ResumesInterruptedReplacement(t *testing.T) {
	root, program, journal := installed(t)
	next := program + ".next"
	must(t, os.WriteFile(next, script, 0o700))
	must(t, os.Rename(next, program))
	if recorded(t, journal, program) {
		t.Fatal("fixture must leave a stale record")
	}
	must(t, Sync(root))
	if !recorded(t, journal, program) {
		t.Fatal("not recorded again")
	}
}

// R-NODE-07: ownership checks are not relaxed for the replacement.
func TestR_NODE_07_LeavesWhatTheInstallationDoesNotOwn(t *testing.T) {
	refused := func(t *testing.T, root, journal string) {
		t.Helper()
		before := read(t, journal)
		if err := Sync(root); err == nil {
			t.Fatal("accepted")
		}
		if !bytes.Equal(before, read(t, journal)) {
			t.Fatal("journal changed")
		}
	}
	t.Run("foreign file at the recorded path", func(t *testing.T) {
		root, program, journal := installed(t)
		next := program + ".next"
		must(t, os.WriteFile(next, []byte("TEST_ONLY_FOREIGN"), 0o700))
		must(t, os.Rename(next, program))
		refused(t, root, journal)
		if string(read(t, program)) != "TEST_ONLY_FOREIGN" {
			t.Fatal("overwritten")
		}
	})
	t.Run("symlink", func(t *testing.T) {
		root, program, journal := installed(t)
		outside := filepath.Join(t.TempDir(), "other-product")
		must(t, os.WriteFile(outside, []byte("TEST_ONLY_FOREIGN"), 0o600))
		must(t, os.Remove(program))
		must(t, os.Symlink(outside, program))
		refused(t, root, journal)
		if string(read(t, outside)) != "TEST_ONLY_FOREIGN" {
			t.Fatal("followed the link")
		}
	})
	t.Run("directory others can write", func(t *testing.T) {
		root, program, journal := installed(t)
		must(t, os.Chmod(filepath.Dir(program), 0o777))
		refused(t, root, journal)
		if string(read(t, program)) != old {
			t.Fatal("overwritten")
		}
	})
	t.Run("no record", func(t *testing.T) {
		root, program, journal := installed(t)
		must(t, os.WriteFile(journal, []byte(`{"schema":1,"owner":"TEST_ONLY_OWNER","files":{}}`), 0o600))
		must(t, Sync(root))
		if string(read(t, program)) != old {
			t.Fatal("adopted an unrecorded file")
		}
	})
	t.Run("no installation journal", func(t *testing.T) {
		root, program, _ := installed(t)
		t.Setenv(ownership.Environment, "")
		must(t, Sync(root))
		if string(read(t, program)) != old {
			t.Fatal("changed without a journal")
		}
	})
}

// The embedded copy is the standalone uninstall entry, never the installer.
func TestR_NODE_07_EmbedsUninstallEntry(t *testing.T) {
	generated, err := os.ReadFile("../../../deploy/node/uninstall.sh")
	must(t, err)
	if !bytes.Equal(generated, script) {
		t.Fatal("run: python3 deploy/node/generate.py")
	}
}
