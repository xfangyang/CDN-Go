// Package esfirewall executes only a trusted deployment-selected local adapter.
// It does not implement host firewall commands. / M3-07，实际安装驱动留 M3-10。
package esfirewall

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const External = "EXTERNAL"
const Managed = "MANAGED"

type Config struct {
	Mode, Driver string
	MasterIPs    []string
}

func FromEnvironment() Config {
	mode := os.Getenv("CDN_MASTER_ES_FIREWALL_MODE")
	if mode == "" {
		mode = External
	}
	return Config{Mode: mode, Driver: os.Getenv("CDN_MASTER_ES_FIREWALL_DRIVER"), MasterIPs: strings.FieldsFunc(os.Getenv("CDN_MASTER_ES_FIREWALL_MASTER_IPS"), func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' })}
}

type Desired struct {
	SchemaVersion int      `json:"schema_version"`
	Port          uint16   `json:"port"`
	SourceIPs     []string `json:"source_ips"`
	SHA256        string   `json:"sha256"`
}

func NewDesired(ips []string) (Desired, error) {
	canonical := make([]string, 0, len(ips))
	for _, raw := range ips {
		ip, e := netip.ParseAddr(raw)
		if e != nil || ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() {
			return Desired{}, fmt.Errorf("ES_FIREWALL_IP_INVALID")
		}
		canonical = append(canonical, ip.Unmap().String())
	}
	slices.Sort(canonical)
	canonical = slices.Compact(canonical)
	value := Desired{SchemaVersion: 1, Port: 9200, SourceIPs: canonical}
	raw, _ := json.Marshal(value)
	digest := sha256.Sum256(raw)
	value.SHA256 = hex.EncodeToString(digest[:])
	return value, nil
}

type Driver struct {
	Path    string
	Timeout time.Duration
}

func (d Driver) Apply(ctx context.Context, desired Desired) error {
	canonical, e := NewDesired(desired.SourceIPs)
	if e != nil || desired.SchemaVersion != 1 || desired.Port != 9200 || canonical.SHA256 != desired.SHA256 || !slices.Equal(canonical.SourceIPs, desired.SourceIPs) {
		return fmt.Errorf("ES_FIREWALL_DESIRED_INVALID")
	}
	if !filepath.IsAbs(d.Path) {
		return fmt.Errorf("ES_FIREWALL_DRIVER_REQUIRED")
	}
	real, e := filepath.EvalSymlinks(d.Path)
	if e != nil || real != filepath.Clean(d.Path) {
		return fmt.Errorf("ES_FIREWALL_DRIVER_UNTRUSTED")
	}
	info, e := os.Lstat(d.Path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Mode().Perm()&0111 == 0 {
		return fmt.Errorf("ES_FIREWALL_DRIVER_UNTRUSTED")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 && stat.Uid != uint32(os.Geteuid()) {
		return fmt.Errorf("ES_FIREWALL_DRIVER_UNTRUSTED")
	}
	for parent := filepath.Dir(d.Path); ; parent = filepath.Dir(parent) {
		directory, e := os.Lstat(parent)
		if e != nil || !directory.IsDir() {
			return fmt.Errorf("ES_FIREWALL_DRIVER_UNTRUSTED")
		}
		owner, ok := directory.Sys().(*syscall.Stat_t)
		if !ok || owner.Uid != 0 && owner.Uid != uint32(os.Geteuid()) || directory.Mode().Perm()&0022 != 0 && (directory.Mode()&os.ModeSticky == 0 || owner.Uid != 0) {
			return fmt.Errorf("ES_FIREWALL_DRIVER_UNTRUSTED")
		}
		if parent == filepath.Dir(parent) {
			break
		}
	}
	raw, e := json.Marshal(desired)
	if e != nil || len(raw) > 4<<20 {
		return fmt.Errorf("ES_FIREWALL_DESIRED_TOO_LARGE")
	}
	timeout := d.Timeout
	if timeout <= 0 || timeout > 10*time.Second {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(ctx, d.Path)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	killGroup := func() error {
		if command.Process == nil {
			return os.ErrProcessDone
		}
		e := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(e, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return e
	}
	command.Cancel = killGroup
	command.WaitDelay = 100 * time.Millisecond
	command.Stdin = bytes.NewReader(raw)
	command.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C"}
	command.Stderr = io.Discard
	var output boundedOutput
	command.Stdout = &output
	e = command.Run()
	if cleanup := killGroup(); cleanup != nil && !errors.Is(cleanup, os.ErrProcessDone) {
		e = errors.Join(e, cleanup)
	}
	if e != nil {
		return &driverFailure{cause: e}
	}
	var applied struct {
		Desired
		Readback bool `json:"readback"`
	}
	decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&applied) != nil || decoder.Decode(new(any)) != io.EOF || !applied.Readback || applied.SchemaVersion != desired.SchemaVersion || applied.Port != desired.Port || applied.SHA256 != desired.SHA256 || !slices.Equal(applied.SourceIPs, desired.SourceIPs) {
		return fmt.Errorf("ES_FIREWALL_READBACK_MISMATCH")
	}
	return nil
}

type driverFailure struct{ cause error }

func (*driverFailure) Error() string   { return "ES_FIREWALL_DRIVER_FAILED" }
func (f *driverFailure) Unwrap() error { return f.cause }

type boundedOutput struct{ bytes.Buffer }

func (b *boundedOutput) Write(raw []byte) (int, error) {
	if b.Len()+len(raw) > 4<<20 {
		return 0, fmt.Errorf("ES_FIREWALL_OUTPUT_TOO_LARGE")
	}
	return b.Buffer.Write(raw)
}
