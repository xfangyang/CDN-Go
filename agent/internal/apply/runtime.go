package apply

import (
	"bytes"
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/nginxsetting"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Runtime interface {
	Test(context.Context, string, nginxsetting.Settings) error
	Reload(context.Context) error
	Stop(context.Context) error
}

type OpenResty struct {
	Binary, EdgeRoot string
	Managed          bool
}

// Failure exposes only a bounded, credential-free summary while preserving the original error chain.
type Failure struct {
	Code, Summary string
	Cause         error
}

func (f *Failure) Error() string { return f.Code + ": " + f.Summary }
func (f *Failure) Unwrap() error { return f.Cause }

func command(ctx context.Context, binary string, args ...string) error {
	raw, err := exec.CommandContext(ctx, binary, args...).CombinedOutput()
	defer clear(raw)
	if err == nil {
		return nil
	}
	category := "process failed"
	for _, candidate := range []string{"unknown directive", "not allowed here", "bind()", "Permission denied", "cannot load certificate", "cannot load certificate key", "failed to load", "getpwnam", "getgrnam", "invalid number", "no memory", "emerg"} {
		if strings.Contains(string(raw), candidate) {
			category = candidate
			break
		}
	}
	return &Failure{Code: "CONFIG_OPENRESTY_COMMAND_FAILED", Summary: fmt.Sprintf("%s; output_bytes=%d; output_sha256=%s", category, len(raw), configbundle.SHA256(raw)), Cause: err}
}
func (o OpenResty) Test(ctx context.Context, dir string, s nginxsetting.Settings) error {
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		return err
	}
	if uint64(s.WorkerRlimitNofile) > limit.Max {
		return fmt.Errorf("CONFIG_NOFILE_HARD_LIMIT")
	}
	if err := render.EnsureLogDirectory(s.LogDir); err != nil {
		return err
	}
	cacheDir, ok := s.Values["cache_dir"].(string)
	if !ok {
		return fmt.Errorf("CONFIG_CACHE_DIRECTORY_INVALID")
	}
	if err := render.EnsureCacheDirectory(cacheDir); err != nil {
		return err
	}
	if err := render.EnsureWorkerDataDirectory(cacheDir); err != nil {
		return err
	}
	if err := prepareRuntimePrefix(dir); err != nil {
		return err
	}
	return command(ctx, o.Binary, "-t", "-p", dir+"/", "-c", "conf/nginx.conf")
}

// nginx creates these prefix resources before/while parsing its configuration,
// including on a failed -t. Create and record them first so U-049 can purge an
// initialized node without adopting files discovered during uninstallation.
func prepareRuntimePrefix(dir string) error {
	if err := state.PrivateDirectory(dir); err != nil {
		return err
	}
	for _, part := range []string{"logs", "client_body_temp", "proxy_temp", "fastcgi_temp", "uwsgi_temp", "scgi_temp"} {
		if err := state.PrivateDirectory(filepath.Join(dir, part)); err != nil {
			return err
		}
	}
	path := filepath.Join(dir, "logs/error.log")
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			return fmt.Errorf("CONFIG_BOOTSTRAP_LOG_UNSAFE")
		}
		return nil // Existing resources are not adopted or truncated.
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return ownership.Record(path, false, true)
}

func (o OpenResty) master() (*os.Process, error) {
	path := filepath.Join(o.EdgeRoot, "run/nginx.pid")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 32 {
		return nil, fmt.Errorf("CONFIG_PID_INVALID")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// nginx -t creates an empty PID file without starting a master.
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 1 {
		return nil, fmt.Errorf("CONFIG_PID_INVALID")
	}
	cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return nil, err
	}
	expected, err := filepath.EvalSymlinks(o.Binary)
	if err != nil {
		return nil, err
	}
	invocation := o.Binary + " -p " + o.EdgeRoot + "/ -c conf/nginx.conf"
	title := strings.TrimSpace(strings.ReplaceAll(string(cmdline), "\x00", " "))
	owned := exe == expected && strings.HasPrefix(title, "nginx: master process "+invocation)
	if !owned && title == invocation {
		// Rosetta/binfmt exposes the translator executable and original argv instead of nginx's title.
		// Require the actual trusted ELF's executable mapping and exclude its worker children.
		maps, mapErr := os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
		status, statusErr := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		parent := parentPID(status)
		if mapErr == nil && statusErr == nil && parent > 0 && mappedExecutable(maps, expected) {
			parentMaps, parentErr := os.ReadFile(fmt.Sprintf("/proc/%d/maps", parent))
			owned = parentErr == nil && !mappedExecutable(parentMaps, expected)
		}
	}
	if !owned {
		return nil, fmt.Errorf("CONFIG_PID_NOT_OWNED")
	}
	return os.FindProcess(pid)
}

func mappedExecutable(raw []byte, path string) bool {
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 6 && strings.Contains(fields[1], "x") && fields[5] == path {
			return true
		}
	}
	return false
}
func parentPID(raw []byte) int {
	for line := range strings.SplitSeq(string(raw), "\n") {
		if strings.HasPrefix(line, "PPid:") {
			n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "PPid:")))
			return n
		}
	}
	return 0
}

func (o OpenResty) Reload(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, err := o.master()
	if err != nil {
		return err
	}
	if p != nil {
		before, err := children(p.Pid)
		if err != nil {
			return errors.Join(err, p.Release())
		}
		if err = p.Signal(syscall.SIGHUP); err != nil {
			return errors.Join(err, p.Release())
		}
		// HUP is asynchronous; wait for the master's next worker generation before probing.
		// This also prevents a rollback HUP and an immediate next apply from coalescing.
		wait, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		for {
			after, readErr := children(p.Pid)
			if readErr != nil {
				return errors.Join(readErr, p.Release())
			}
			for child := range after {
				if !before[child] {
					return p.Release()
				}
			}
			timer := time.NewTimer(20 * time.Millisecond)
			select {
			case <-wait.Done():
				timer.Stop()
				return errors.Join(fmt.Errorf("CONFIG_RELOAD_NOT_ACKNOWLEDGED"), wait.Err(), p.Release())
			case <-timer.C:
			}
		}
	}
	// A hard process/container stop leaves filesystem Unix socket names behind.
	// Never unlink these while a verified master is running (the branch above).
	if err = o.cleanStaleMeteringSockets(ctx); err != nil {
		return err
	}
	if o.Managed {
		return command(ctx, "systemctl", "start", "cdn-edge.service")
	}
	if err = prepareRuntimePrefix(o.EdgeRoot); err != nil {
		return err
	}
	// The initial fixture bootstrap runs before the M3-10 systemd units are delivered.
	// Subsequent reloads signal only the master whose executable and prefix are verified.
	if err = command(ctx, o.Binary, "-p", o.EdgeRoot+"/", "-c", "conf/nginx.conf"); err != nil {
		return err
	}
	pid := filepath.Join(o.EdgeRoot, "run/nginx.pid")
	info, err := os.Lstat(pid)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("CONFIG_PID_INVALID")
	}
	if err = os.Chmod(pid, 0600); err != nil {
		return err
	}
	return ownership.Record(pid, false, true)
}

func children(pid int) (map[string]bool, error) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", pid, pid))
	if err != nil {
		return nil, err
	}
	result := map[string]bool{}
	for _, id := range strings.Fields(string(raw)) {
		result[id] = true
	}
	return result, nil
}
func (o OpenResty) Stop(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, err := o.master()
	if err != nil || p == nil {
		return err
	}
	return errors.Join(p.Signal(syscall.SIGQUIT), p.Release())
}

// readPrivateJSON never follows bundle or state symlinks.
func readPrivateJSON(path string, max int64) ([]byte, error) {
	return crypto.ReadPrivateFile(path, max)
}

// Reopen validates the actual master before signaling; a forged PID cannot be used. / U-049.
func (o OpenResty) Reopen(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, e := o.master()
	if e != nil || p == nil {
		return e
	}
	return errors.Join(p.Signal(syscall.SIGUSR1), p.Release())
}
