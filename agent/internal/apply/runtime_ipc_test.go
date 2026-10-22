package apply

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func m307IPCDirectory(t *testing.T) string {
	t.Helper()
	root, e := os.MkdirTemp("/tmp", "cdn-m307-ipc-")
	must(t, e)
	t.Cleanup(func() { must(t, os.RemoveAll(root)) })
	must(t, os.Mkdir(filepath.Join(root, "run"), 0700))
	return root
}
func TestM307StaleMeteringSocketCleanupIsNarrow(t *testing.T) {
	root := m307IPCDirectory(t)
	runtime := OpenResty{EdgeRoot: root}
	for _, name := range []string{"mh.sock", "ms.sock", "foreign.sock"} {
		path := filepath.Join(root, "run", name)
		listener, e := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		must(t, e)
		listener.SetUnlinkOnClose(false)
		must(t, listener.Close())
	}
	must(t, runtime.cleanStaleMeteringSockets(t.Context()))
	for _, name := range []string{"mh.sock", "ms.sock"} {
		if _, e := os.Lstat(filepath.Join(root, "run", name)); !os.IsNotExist(e) {
			t.Fatal("stale generated socket was not removed", name, e)
		}
	}
	if _, e := os.Lstat(filepath.Join(root, "run/foreign.sock")); e != nil {
		t.Fatal("unrelated socket was removed", e)
	}
	must(t, runtime.cleanStaleMeteringSockets(t.Context()))
}
func TestM307LiveOrUnsafeMeteringSocketNotRemoved(t *testing.T) {
	t.Run("live", func(t *testing.T) {
		root := m307IPCDirectory(t)
		path := filepath.Join(root, "run/mh.sock")
		listener, e := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		must(t, e)
		defer listener.Close()
		if e = (OpenResty{EdgeRoot: root}).cleanStaleMeteringSockets(t.Context()); e == nil {
			t.Fatal("live endpoint was removed")
		}
		if _, e = os.Lstat(path); e != nil {
			t.Fatal("live socket disappeared", e)
		}
	})
	for _, kind := range []string{"regular", "symlink", "permissions", "directory_symlink", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			root := m307IPCDirectory(t)
			path := filepath.Join(root, "run/mh.sock")
			ctx := t.Context()
			switch kind {
			case "regular":
				must(t, os.WriteFile(path, []byte("TEST ONLY foreign file"), 0600))
			case "symlink":
				must(t, os.Symlink(filepath.Join(root, "outside"), path))
			case "permissions":
				must(t, os.Chmod(filepath.Join(root, "run"), 0755))
			case "directory_symlink":
				must(t, os.Remove(filepath.Join(root, "run")))
				must(t, os.Symlink(root, filepath.Join(root, "run")))
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if e := (OpenResty{EdgeRoot: root}).cleanStaleMeteringSockets(ctx); e == nil {
				t.Fatal("unsafe cleanup was accepted", kind)
			}
		})
	}
}

func TestM307ChangedSocketInodeIsPreserved(t *testing.T) {
	root := m307IPCDirectory(t)
	path := filepath.Join(root, "run/mh.sock")
	original, e := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	must(t, e)
	original.SetUnlinkOnClose(false)
	defer original.Close()
	info, e := os.Lstat(path)
	must(t, e)
	must(t, os.Remove(path))
	replacement, e := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	must(t, e)
	defer replacement.Close()
	if e = removeSameMeteringSocket(path, info); e == nil {
		t.Fatal("replacement socket inode was removed")
	}
	if _, e = os.Lstat(path); e != nil {
		t.Fatal("replacement socket disappeared", e)
	}
}
