// Package upgrade keeps recovery outside the process being replaced. / R-NODE-07。
package upgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentupgrade"
	"cdn-go/pkg/crypto"
)

type Journal struct {
	Schema       int                  `json:"schema"`
	Payload      agentupgrade.Payload `json:"payload"`
	NodeID       uint64               `json:"node_id"`
	TaskID       uint64               `json:"task_id"`
	Revision     uint64               `json:"revision"`
	ConfigPath   string               `json:"config_path"`
	Binary       string               `json:"binary"`
	SourceSHA256 string               `json:"source_sha256"`
	Phase        string               `json:"phase"`
	Deadline     time.Time            `json:"deadline"`
	RestartedAt  time.Time            `json:"restarted_at"`
	LastAck      time.Time            `json:"last_ack"`
}

func directory(cfg config.Config) string { return filepath.Join(cfg.Root, "upgrades") }
func jobDirectory(cfg config.Config, j Journal) string {
	return filepath.Join(directory(cfg), strconv.FormatUint(j.Payload.TargetID, 10))
}
func load(cfg config.Config) (*Journal, error) {
	path := filepath.Join(directory(cfg), "active.json")
	if _, e := os.Lstat(path); errors.Is(e, os.ErrNotExist) {
		return nil, nil
	} else if e != nil {
		return nil, e
	}
	raw, e := crypto.ReadPrivateFile(path, 16384)
	if e != nil {
		return nil, e
	}
	var j Journal
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&j) != nil || d.Decode(new(any)) != io.EOF || j.Schema != 1 || j.Payload.Validate() != nil || j.NodeID == 0 || j.TaskID == 0 || j.Revision == 0 || j.Binary != filepath.Join(cfg.Root, "bin", "cdn-agent") || !filepath.IsAbs(j.ConfigPath) || !slicesPhase(j.Phase) {
		return nil, fmt.Errorf("AGENT_UPGRADE_JOURNAL_INVALID")
	}
	return &j, nil
}
func slicesPhase(s string) bool {
	switch s {
	case "PREPARED", "SWITCHING", "SWITCHED", "HEALTHY", "ROLLING_BACK", "ROLLED_BACK", "DONE":
		return true
	}
	return false
}
func save(cfg config.Config, j Journal) error {
	raw, e := json.Marshal(j)
	if e != nil {
		return e
	}
	return state.AtomicWrite(filepath.Join(directory(cfg), "active.json"), raw)
}
func Active(cfg config.Config) (bool, error) {
	j, e := load(cfg)
	return j != nil && j.Phase != "DONE", e
}
func fileDigest(path string) (digest string, err error) {
	before, e := os.Lstat(path)
	if e != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0022 != 0 || before.Size() > 8<<30 {
		return "", fmt.Errorf("AGENT_UPGRADE_FILE_INVALID")
	}
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	actual, e := f.Stat()
	if e != nil || !os.SameFile(before, actual) {
		return "", fmt.Errorf("AGENT_UPGRADE_FILE_CHANGED")
	}
	h := sha256.New()
	_, e = io.Copy(h, io.LimitReader(f, 8<<30+1))
	if e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// copyBinary never renames over an executable until its expected bytes have been fsynced. / 原子替换及上一版本独立保存。
func copyBinary(source, destination, expected string) (err error) {
	digest, e := fileDigest(source)
	if e != nil || digest != expected {
		return fmt.Errorf("AGENT_UPGRADE_BINARY_DIGEST_INVALID")
	}
	if e = state.PrivateDirectory(filepath.Dir(destination)); e != nil {
		return e
	}
	f, e := os.Open(source)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	out, e := os.CreateTemp(filepath.Dir(destination), ".upgrade-")
	if e != nil {
		return e
	}
	name := out.Name()
	closed := false
	defer func() {
		if !closed {
			err = errors.Join(err, out.Close())
		}
		if e := os.Remove(name); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}()
	h := sha256.New()
	if _, e = io.Copy(io.MultiWriter(out, h), io.LimitReader(f, 8<<30+1)); e != nil {
		return e
	}
	if hex.EncodeToString(h.Sum(nil)) != expected {
		return fmt.Errorf("AGENT_UPGRADE_BINARY_CHANGED")
	}
	if e = out.Chmod(0700); e != nil {
		return e
	}
	if e = out.Sync(); e != nil {
		return e
	}
	err = out.Close()
	closed = true
	if err != nil {
		return err
	}
	if info, e := os.Lstat(destination); e == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("AGENT_UPGRADE_DESTINATION_INVALID")
	} else if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if e = os.Rename(name, destination); e != nil {
		return e
	}
	dir, e := os.Open(filepath.Dir(destination))
	if e != nil {
		return e
	}
	if e = errors.Join(dir.Sync(), dir.Close()); e != nil {
		return e
	}
	return ownership.Record(destination, false, true)
}
func binaryVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var output limitedOutput
	c := exec.CommandContext(ctx, path, "--version")
	c.Stdout = &output
	c.Stderr = &output
	if e := c.Run(); e != nil {
		return "", fmt.Errorf("AGENT_UPGRADE_BINARY_VERSION_FAILED")
	}
	return strings.TrimSpace(output.String()), nil
}

type limitedOutput struct{ bytes.Buffer }

func (b *limitedOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 1024 {
		return 0, fmt.Errorf("AGENT_UPGRADE_OUTPUT_LIMIT")
	}
	return b.Buffer.Write(p)
}

// Prepare runs under the existing Agent identity lock; the recovery copy is durable before launch.
func Prepare(ctx context.Context, cfg config.Config, path, current string, nodeID uint64, t *pb.NodeTask) (*Journal, error) {
	p, e := agentupgrade.Decode(t.Payload)
	if e != nil || p.Source != current || !filepath.IsAbs(path) {
		return nil, fmt.Errorf("AGENT_UPGRADE_TASK_INVALID")
	}
	if e = state.PrivateDirectory(directory(cfg)); e != nil {
		return nil, e
	}
	old, e := load(cfg)
	if e != nil {
		return nil, e
	}
	if old != nil && old.Phase != "DONE" {
		if old.TaskID != t.Id || old.Revision != t.LeaseRevision || old.Payload != p {
			return nil, fmt.Errorf("AGENT_UPGRADE_ALREADY_RUNNING")
		}
		return old, nil
	}
	binary := filepath.Join(cfg.Root, "bin", "cdn-agent")
	exe, e := os.Executable()
	if e != nil {
		return nil, e
	}
	a, e := os.Stat(exe)
	if e != nil {
		return nil, e
	}
	b, e := os.Lstat(binary)
	if e != nil || !b.Mode().IsRegular() || !os.SameFile(a, b) {
		return nil, fmt.Errorf("AGENT_UPGRADE_SERVICE_PATH_REQUIRED")
	}
	v, e := binaryVersion(ctx, binary)
	if e != nil || v != current {
		return nil, fmt.Errorf("AGENT_UPGRADE_SOURCE_VERSION_CHANGED")
	}
	digest, e := fileDigest(binary)
	if e != nil {
		return nil, e
	}
	j := Journal{Schema: 1, Payload: p, NodeID: nodeID, TaskID: t.Id, Revision: t.LeaseRevision, ConfigPath: path, Binary: binary, SourceSHA256: digest, Phase: "PREPARED"}
	if e = copyBinary(binary, filepath.Join(jobDirectory(cfg, j), "previous"), digest); e != nil {
		return nil, e
	}
	if e = save(cfg, j); e != nil {
		return nil, e
	}
	return &j, nil
}

type health struct {
	Version string    `json:"version"`
	NodeID  uint64    `json:"node_id"`
	PID     int       `json:"pid"`
	At      time.Time `json:"at"`
	Healthy bool      `json:"healthy"`
}

func MarkHealthy(cfg config.Config, version string, nodeID uint64) error {
	return MarkHealth(cfg, version, nodeID, true)
}
func MarkHealth(cfg config.Config, version string, nodeID uint64, healthy bool) error {
	raw, e := json.Marshal(health{version, nodeID, os.Getpid(), time.Now().UTC(), healthy})
	if e != nil {
		return e
	}
	return state.AtomicWrite(filepath.Join(directory(cfg), "health.json"), raw)
}
func ready(cfg config.Config, j Journal, version string) error {
	raw, e := crypto.ReadPrivateFile(filepath.Join(directory(cfg), "health.json"), 2048)
	if e != nil {
		return e
	}
	var h health
	if json.Unmarshal(raw, &h) != nil || !h.Healthy || h.Version != version || h.NodeID != j.NodeID || h.PID <= 0 || h.At.Before(j.RestartedAt) || h.At.After(time.Now()) || time.Since(h.At) > agentupgrade.OfflineAfter || syscall.Kill(h.PID, 0) != nil {
		return fmt.Errorf("AGENT_UPGRADE_NOT_HEALTHY")
	}
	return nil
}
