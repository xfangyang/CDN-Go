package apply

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// cleanStaleMeteringSockets is used only after master() verified no live owned
// master. Limit cleanup to the two generated IPC paths under the private run
// directory; an active endpoint, foreign file or inode race fails closed.
func (o OpenResty) cleanStaleMeteringSockets(ctx context.Context) error {
	for _, dir := range []string{o.EdgeRoot, filepath.Join(o.EdgeRoot, "run")} {
		info, e := os.Lstat(dir)
		if e != nil {
			return e
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			return fmt.Errorf("CONFIG_IPC_DIRECTORY_UNSAFE")
		}
	}
	for _, name := range []string{"mh.sock", "ms.sock"} {
		if e := ctx.Err(); e != nil {
			return e
		}
		path := filepath.Join(o.EdgeRoot, "run", name)
		info, e := os.Lstat(path)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("CONFIG_IPC_PATH_UNSAFE")
		}
		dialCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		connection, dialErr := (&net.Dialer{}).DialContext(dialCtx, "unix", path)
		cancel()
		if dialErr == nil {
			return errors.Join(fmt.Errorf("CONFIG_IPC_IN_USE"), connection.Close())
		}
		if errors.Is(dialErr, os.ErrNotExist) {
			continue
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return fmt.Errorf("CONFIG_IPC_PROBE_FAILED: %w", dialErr)
		}
		if e = removeSameMeteringSocket(path, info); e != nil {
			return e
		}
	}
	return nil
}

func removeSameMeteringSocket(path string, previous os.FileInfo) error {
	current, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	if !os.SameFile(previous, current) || current.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("CONFIG_IPC_CHANGED")
	}
	return os.Remove(path)
}
