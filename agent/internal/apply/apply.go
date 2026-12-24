// Package apply implements the durable R-AGENT-04 configuration state machine.
package apply

import (
	"bytes"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/probe"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/firewallsetting"
	"cdn-go/pkg/nginxsetting"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"time"
)

type Source interface {
	Config(context.Context, uint64, ed25519.PublicKey) ([]byte, configbundle.Metadata, error)
	ConfigResult(context.Context, *pb.ConfigResultRequest) error
}
type Renderer interface {
	Render(string, configbundle.Bundle, configbundle.Metadata) (render.Plan, error)
}
type Journal struct {
	Schema    int                     `json:"schema"`
	Current   uint64                  `json:"current,string"`
	Previous  uint64                  `json:"previous,string"`
	Completed uint64                  `json:"completed,string"`
	Flight    uint64                  `json:"flight,string"`
	Phase     string                  `json:"phase"`
	Pending   *pb.ConfigResultRequest `json:"pending,omitempty"`
}

// Timing contains only stage timestamps, never configuration contents or credentials.
type Timing struct {
	Version      uint64    `json:"version"`
	StartedAt    time.Time `json:"started_at"`
	DownloadedAt time.Time `json:"downloaded_at"`
	RenderedAt   time.Time `json:"rendered_at"`
	TestedAt     time.Time `json:"tested_at"`
	SwitchedAt   time.Time `json:"switched_at"`
	ReloadedAt   time.Time `json:"reloaded_at"`
	ProbedAt     time.Time `json:"probed_at"`
	ReportedAt   time.Time `json:"reported_at"`
}

type appliedIdentity struct {
	version uint64
	sha256  string
}

type Engine struct {
	Store           *state.Store
	Source          Source
	NodeID          uint64
	Public          ed25519.PublicKey
	EdgeRoot        string
	Renderer        Renderer
	Runtime         Runtime
	Probe           func(context.Context, render.Plan) error
	journal         Journal
	current         atomic.Pointer[appliedIdentity]
	runtimeRevision atomic.Uint64
	logDir          atomic.Value
	cacheDir        atomic.Value
	firewall        atomic.Pointer[firewallsetting.CC]
}

// RuntimeHome is the directory of the runtime package the OpenResty binary belongs to
// (the binary is <home>/nginx/sbin/openresty, three levels down).
func RuntimeHome(binary string) (string, error) {
	resolved, err := filepath.EvalSymlinks(binary)
	if err != nil {
		return "", err
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(resolved))), nil
}

// hasSlice reports an OpenResty built with the slice module. / R-SITE-06
func hasSlice(binary string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, binary, "-V").CombinedOutput()
	return err == nil && bytes.Contains(raw, []byte("--with-http_slice_module"))
}

func New(cfg config.Config, store *state.Store, identity *state.Identity, source Source) (*Engine, error) {
	home, err := RuntimeHome(cfg.OpenRestyBinary)
	if err != nil {
		return nil, err
	}
	e := &Engine{Store: store, Source: source, NodeID: identity.NodeID, Public: append(ed25519.PublicKey(nil), identity.ConfigSigningPublicKey...), EdgeRoot: cfg.EdgeDirectory(), Probe: probe.Check}
	e.Renderer = render.Renderer{EdgeRoot: e.EdgeRoot, RuntimeHome: home, GeoRoot: cfg.Root, Slice: hasSlice(cfg.OpenRestyBinary)}
	e.Runtime = OpenResty{Binary: cfg.OpenRestyBinary, EdgeRoot: e.EdgeRoot, Managed: cfg.ManagedServices}
	return e, nil
}
func (e *Engine) Current() uint64 {
	version, _ := e.AppliedIdentity()
	return version
}

// AppliedIdentity is one atomic read of the verified version and signed digest.
func (e *Engine) AppliedIdentity() (uint64, string) {
	if applied := e.current.Load(); applied != nil {
		return applied.version, applied.sha256
	}
	return 0, ""
}

// RuntimeRevision changes at the start and finish of a runtime switch. An odd
// value means telemetry readers may still encounter more than one generation.
func (e *Engine) RuntimeRevision() uint64 { return e.runtimeRevision.Load() }

func (e *Engine) LogDirectory() string {
	if v := e.logDir.Load(); v != nil {
		return v.(string)
	}
	return ""
}

func (e *Engine) storeCacheDir(values map[string]any) {
	if dir, ok := values["cache_dir"].(string); ok {
		e.cacheDir.Store(dir)
	}
}

// storeFirewall keeps the applied 防火墙配置 for the kernel-ban worker; none when the master sent none. / M7-04
func (e *Engine) storeFirewall(b configbundle.Bundle) {
	var cc firewallsetting.CC
	if raw, ok := b.Firewall["cc"]; ok && json.Unmarshal(raw, &cc) == nil {
		e.firewall.Store(&cc)
		return
	}
	e.firewall.Store(nil)
}

// Firewall returns the applied firewall settings, false when none were configured.
func (e *Engine) Firewall() (firewallsetting.CC, bool) {
	if cc := e.firewall.Load(); cc != nil {
		return *cc, true
	}
	return firewallsetting.CC{}, false
}

// CacheDirectory is the applied proxy_cache_path, used by purge tasks.
func (e *Engine) CacheDirectory() string {
	if v := e.cacheDir.Load(); v != nil {
		return v.(string)
	}
	return ""
}

// CheckHealth reuses the actual configured protocol probes without reloading OpenResty. / R-NODE-07。
func (e *Engine) CheckHealth(ctx context.Context) error {
	v := e.Current()
	if v == 0 {
		return fmt.Errorf("AGENT_UPGRADE_CONFIG_NOT_READY")
	}
	_, p, err := e.load(v)
	if err != nil {
		return err
	}
	return e.Probe(ctx, p)
}
func (e *Engine) directory(v uint64) string {
	return filepath.Join(e.Store.Root, "bundles", strconv.FormatUint(v, 10))
}
func (e *Engine) runtimeDirectory(v uint64) string { return filepath.Join(e.directory(v), "runtime") }
func (e *Engine) save(j Journal) error {
	raw, err := json.Marshal(j)
	if err != nil {
		return err
	}
	defer clear(raw)
	if err = e.Store.SaveConfigState(raw); err != nil {
		return err
	}
	e.journal = j
	return nil
}
func decode(raw []byte, value any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(value) != nil || d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("CONFIG_LOCAL_STATE_INVALID")
	}
	return nil
}
func (e *Engine) bootstrap() error {
	if !nginxsetting.ValidDirectory(e.EdgeRoot) {
		return fmt.Errorf("CONFIG_EDGE_ROOT_INVALID")
	}
	if err := state.PrivateDirectory(filepath.Join(e.Store.Root, "bundles")); err != nil {
		return err
	}
	if err := os.MkdirAll(e.EdgeRoot, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(e.EdgeRoot)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("CONFIG_EDGE_ROOT_UNSAFE")
	}
	for _, part := range []string{"run", "conf"} {
		if err = state.PrivateDirectory(filepath.Join(e.EdgeRoot, part)); err != nil {
			return err
		}
	}
	path := filepath.Join(e.EdgeRoot, "conf/nginx.conf")
	want := []byte("include '" + e.EdgeRoot + "/current/conf/nginx.conf';\n")
	if _, err = os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return state.AtomicWrite(path, want)
	} else if err != nil {
		return err
	}
	raw, err := readPrivateJSON(path, 4096)
	if err != nil || !bytes.Equal(raw, want) {
		return fmt.Errorf("CONFIG_BOOTSTRAP_NOT_OWNED")
	}
	return nil
}
func syncDirectory(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
func (e *Engine) activate(v uint64) (err error) {
	path := filepath.Join(e.EdgeRoot, "current")
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("CONFIG_CURRENT_NOT_OWNED")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if v == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return syncDirectory(e.EdgeRoot)
	}
	f, err := os.CreateTemp(e.EdgeRoot, ".current-")
	if err != nil {
		return err
	}
	name := f.Name()
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Remove(name); err != nil {
		return err
	}
	defer func() {
		if cleanup := os.Remove(name); cleanup != nil && !errors.Is(cleanup, os.ErrNotExist) {
			err = errors.Join(err, cleanup)
		}
	}()
	if err = os.Symlink(e.runtimeDirectory(v), name); err != nil {
		return err
	}
	if err = os.Rename(name, path); err != nil {
		return err
	}
	if err = syncDirectory(e.EdgeRoot); err != nil {
		return err
	}
	return ownership.RecordLink(path)
}
func (e *Engine) load(v uint64) (configbundle.Bundle, render.Plan, error) {
	var b configbundle.Bundle
	var p render.Plan
	var m configbundle.Metadata
	if v == 0 {
		return b, p, configbundle.ErrInvalid
	}
	for _, dir := range []string{e.directory(v), e.runtimeDirectory(v)} {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			return b, p, fmt.Errorf("CONFIG_BUNDLE_DIRECTORY_INVALID")
		}
	}
	raw, err := readPrivateJSON(filepath.Join(e.directory(v), "metadata.json"), 4096)
	if err != nil {
		return b, p, err
	}
	if err = decode(raw, &m); err != nil || m.Version != v || m.NodeID != e.NodeID {
		return b, p, configbundle.ErrInvalid
	}
	wire, err := readPrivateJSON(filepath.Join(e.directory(v), "bundle.gz"), configbundle.MaxCompressedBytes)
	if err != nil {
		return b, p, err
	}
	defer clear(wire)
	if err = configbundle.Verify(e.Public, m, wire); err != nil {
		return b, p, err
	}
	b, err = configbundle.Decode(wire)
	if err != nil || b.Node.ID != strconv.FormatUint(e.NodeID, 10) {
		return b, p, configbundle.ErrInvalid
	}
	raw, err = readPrivateJSON(filepath.Join(e.directory(v), "plan.json"), 16384)
	if err != nil {
		return b, p, err
	}
	if err = decode(raw, &p); err != nil || p.Version != v || p.SHA256 != m.SHA256 {
		return b, p, configbundle.ErrInvalid
	}
	return b, p, nil
}
func (e *Engine) verify(ctx context.Context, p render.Plan) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var last error
	var stable time.Time
	for {
		if last = e.Probe(ctx, p); last == nil {
			if stable.IsZero() {
				stable = time.Now()
			}
			if time.Since(stable) >= 160*time.Millisecond {
				return nil
			}
		} else {
			stable = time.Time{}
		}
		timer := time.NewTimer(40 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.Join(fmt.Errorf("CONFIG_PROBE_FAILED"), last, ctx.Err())
		case <-timer.C:
		}
	}
}

// Recover uses only trusted local material; master availability is irrelevant to rollback.
func (e *Engine) Recover(ctx context.Context) error {
	if err := e.bootstrap(); err != nil {
		return err
	}
	raw, err := e.Store.ConfigState()
	if err != nil {
		return err
	}
	if raw == nil {
		i, err := e.Store.Load()
		if err != nil {
			return err
		}
		if i == nil || i.AppliedVersion != 0 {
			return fmt.Errorf("CONFIG_JOURNAL_MISSING")
		}
		if _, err = os.Lstat(filepath.Join(e.EdgeRoot, "current")); err == nil {
			return fmt.Errorf("CONFIG_CURRENT_WITHOUT_JOURNAL")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return e.save(Journal{Schema: 1})
	}
	defer clear(raw)
	var j Journal
	if err = decode(raw, &j); err != nil || j.Schema != 1 || j.Current > j.Completed || j.Previous > j.Current || j.Completed > 1<<63-1 || j.Flight > 1<<63-1 || j.Flight != 0 && j.Flight <= j.Completed || j.Flight == 0 && j.Phase != "" || j.Flight != 0 && (j.Phase != "DOWNLOADING" && j.Phase != "STAGED" && j.Phase != "SWITCHED" && j.Phase != "ROLLING_BACK") {
		return fmt.Errorf("CONFIG_JOURNAL_INVALID")
	}
	if j.Pending != nil && (j.Flight != 0 || j.Pending.Version != j.Completed || (j.Pending.Status != "APPLIED" && j.Pending.Status != "FAILED")) {
		return fmt.Errorf("CONFIG_JOURNAL_RESULT_INVALID")
	}
	e.journal = j
	var applied render.Plan
	if j.Flight != 0 || j.Current != 0 {
		e.runtimeRevision.Add(1)
		defer e.runtimeRevision.Add(1)
	}
	if j.Flight != 0 {
		if applied, err = e.rollback(ctx); err != nil {
			return err
		}
		if err = e.finishFailure("CONFIG_INTERRUPTED", "interrupted application recovered to last good configuration"); err != nil {
			return err
		}
	} else if j.Current != 0 {
		b, p, err := e.load(j.Current)
		if err != nil {
			return err
		}
		settings, err := nginxsetting.Resolve(b.Nginx)
		if err != nil {
			return err
		}
		if err = e.Runtime.Test(ctx, e.runtimeDirectory(j.Current), settings); err != nil {
			return err
		}
		if err = e.activate(j.Current); err != nil {
			return err
		}
		if err = e.Runtime.Reload(ctx); err != nil {
			return err
		}
		if err = e.verify(ctx, p); err != nil {
			return err
		}
		applied = p
	}
	if e.journal.Current != 0 {
		b, _, err := e.load(e.journal.Current)
		if err != nil {
			return err
		}
		settings, err := nginxsetting.Resolve(b.Nginx)
		if err != nil {
			return err
		}
		e.logDir.Store(settings.LogDir)
		e.storeCacheDir(settings.Values)
		e.storeFirewall(b)
	}
	e.current.Store(&appliedIdentity{version: applied.Version, sha256: applied.SHA256})
	if err = e.Store.SetApplied(e.journal.Current); err != nil {
		return err
	}
	return e.GC()
}

func (e *Engine) rollback(ctx context.Context) (render.Plan, error) {
	j := e.journal
	j.Phase = "ROLLING_BACK"
	if err := e.save(j); err != nil {
		return render.Plan{}, err
	}
	if j.Current == 0 {
		if err := e.Runtime.Stop(ctx); err != nil {
			return render.Plan{}, err
		}
		return render.Plan{}, e.activate(0)
	}
	b, plan, err := e.load(j.Current)
	if err != nil {
		return render.Plan{}, err
	}
	settings, err := nginxsetting.Resolve(b.Nginx)
	if err != nil {
		return render.Plan{}, err
	}
	if err = e.Runtime.Test(ctx, e.runtimeDirectory(j.Current), settings); err != nil {
		return render.Plan{}, err
	}
	if err = e.activate(j.Current); err != nil {
		return render.Plan{}, err
	}
	if err = e.Runtime.Reload(ctx); err != nil {
		return render.Plan{}, err
	}
	if err = e.verify(ctx, plan); err != nil {
		return render.Plan{}, err
	}
	return plan, nil
}
func (e *Engine) finishFailure(code, summary string) error {
	j := e.journal
	j.Completed = j.Flight
	j.Flight = 0
	j.Phase = ""
	j.Pending = &pb.ConfigResultRequest{Version: j.Completed, Status: "FAILED", RollbackVersion: j.Current, ErrorCode: code, ErrorSummary: summary}
	return e.save(j)
}

// Flush retains the exact terminal result until its authenticated POST succeeds.
func (e *Engine) Flush(ctx context.Context) error {
	if e.journal.Flight != 0 {
		if err := e.Recover(ctx); err != nil {
			return err
		}
	}
	if err := e.Store.SetApplied(e.journal.Current); err != nil {
		return err
	}
	if e.journal.Pending == nil {
		return nil
	}
	if err := e.Source.ConfigResult(ctx, e.journal.Pending); err != nil {
		return err
	}
	if e.journal.Pending.Status == "APPLIED" {
		path := filepath.Join(e.directory(e.journal.Pending.Version), "timing.json")
		raw, err := readPrivateJSON(path, 8192)
		if err != nil {
			return err
		}
		var timing Timing
		if err = decode(raw, &timing); err != nil {
			return err
		}
		timing.ReportedAt = time.Now().UTC()
		raw, err = json.Marshal(timing)
		if err != nil {
			return err
		}
		if err = state.AtomicWrite(path, raw); err != nil {
			return err
		}
	}
	j := e.journal
	j.Pending = nil
	if err := e.save(j); err != nil {
		return err
	}
	return e.GC()
}

func (e *Engine) failed(code string, cause error, switched bool) error {
	summary := "configuration application failed at " + code
	var failure *Failure
	if errors.As(cause, &failure) {
		summary = failure.Summary
	}
	if switched {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := e.rollback(ctx); err != nil {
			return &Failure{Code: "CONFIG_ROLLBACK_FAILED", Summary: "last good configuration could not be confirmed; recovery remains pending", Cause: errors.Join(cause, err)}
		}
	}
	if err := e.finishFailure(code, summary); err != nil {
		return err
	}
	return &Failure{Code: code, Summary: summary, Cause: cause}
}

func (e *Engine) Apply(ctx context.Context, v uint64) error {
	if e.journal.Flight != 0 {
		if err := e.Recover(ctx); err != nil {
			return err
		}
	}
	if err := e.Flush(ctx); err != nil {
		return err
	}
	if v == 0 || v <= e.journal.Completed {
		return nil
	}
	if v > 1<<63-1 {
		return configbundle.ErrInvalid
	}
	j := e.journal
	j.Flight = v
	j.Phase = "DOWNLOADING"
	if err := e.save(j); err != nil {
		return err
	}
	timing := Timing{Version: v, StartedAt: time.Now().UTC()}
	wire, m, err := e.Source.Config(ctx, v, e.Public)
	defer clear(wire)
	if err != nil {
		return e.failed("CONFIG_DOWNLOAD_FAILED", err, false)
	}
	timing.DownloadedAt = time.Now().UTC()
	if m.NodeID != e.NodeID || m.Version != v || configbundle.Verify(e.Public, m, wire) != nil {
		return e.failed("CONFIG_SIGNATURE_FAILED", configbundle.ErrInvalid, false)
	}
	b, err := configbundle.Decode(wire)
	if err != nil || b.Node.ID != strconv.FormatUint(e.NodeID, 10) || b.SchemaVersion != m.Schema {
		return e.failed("CONFIG_SCHEMA_FAILED", configbundle.ErrInvalid, false)
	}
	// U-043: a successful HUP can still replace a resized zone with empty memory.
	// Reject live size changes before switching so uncollected minutes survive.
	if e.journal.Current != 0 {
		previous, _, loadErr := e.load(e.journal.Current)
		if loadErr != nil {
			return e.failed("CONFIG_CURRENT_INVALID", loadErr, false)
		}
		oldSettings, oldErr := nginxsetting.Resolve(previous.Nginx)
		newSettings, newErr := nginxsetting.Resolve(b.Nginx)
		if oldErr != nil || newErr != nil {
			return e.failed("CONFIG_SCHEMA_FAILED", errors.Join(oldErr, newErr), false)
		}
		if oldSettings.PolicyBytes != newSettings.PolicyBytes || oldSettings.MeteringBytes != newSettings.MeteringBytes || oldSettings.ConnectionBytes != newSettings.ConnectionBytes {
			return e.failed("CONFIG_SHARED_MEMORY_RESIZE_REQUIRES_RESTART", fmt.Errorf("live shared dictionary capacity change is not supported"), false)
		}
	}
	if err = state.PrivateDirectory(e.directory(v)); err != nil {
		return e.failed("CONFIG_STAGE_FAILED", err, false)
	}
	if err = state.AtomicWrite(filepath.Join(e.directory(v), "bundle.gz"), wire); err != nil {
		return e.failed("CONFIG_STAGE_FAILED", err, false)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return e.failed("CONFIG_STAGE_FAILED", err, false)
	}
	if err = state.AtomicWrite(filepath.Join(e.directory(v), "metadata.json"), raw); err != nil {
		return e.failed("CONFIG_STAGE_FAILED", err, false)
	}
	plan, err := e.Renderer.Render(e.runtimeDirectory(v), b, m)
	if err != nil {
		return e.failed("CONFIG_RENDER_FAILED", err, false)
	}
	timing.RenderedAt = time.Now().UTC()
	raw, err = json.Marshal(plan)
	if err != nil {
		return e.failed("CONFIG_STAGE_FAILED", err, false)
	}
	if err = state.AtomicWrite(filepath.Join(e.directory(v), "plan.json"), raw); err != nil {
		return e.failed("CONFIG_STAGE_FAILED", err, false)
	}
	s, err := nginxsetting.Resolve(b.Nginx)
	if err != nil {
		return e.failed("CONFIG_SCHEMA_FAILED", err, false)
	}
	testCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	err = e.Runtime.Test(testCtx, e.runtimeDirectory(v), s)
	cancel()
	if err != nil {
		return e.failed("CONFIG_SYNTAX_FAILED", err, false)
	}
	timing.TestedAt = time.Now().UTC()
	j = e.journal
	j.Phase = "STAGED"
	if err = e.save(j); err != nil {
		return err
	}
	e.runtimeRevision.Add(1)
	defer e.runtimeRevision.Add(1)
	if err = e.activate(v); err != nil {
		return e.failed("CONFIG_SWITCH_FAILED", err, true)
	}
	timing.SwitchedAt = time.Now().UTC()
	j.Phase = "SWITCHED"
	if err = e.save(j); err != nil {
		return e.failed("CONFIG_STATE_FAILED", err, true)
	}
	if err = e.Runtime.Reload(ctx); err != nil {
		return e.failed("CONFIG_RELOAD_FAILED", err, true)
	}
	timing.ReloadedAt = time.Now().UTC()
	if err = e.verify(ctx, plan); err != nil {
		return e.failed("CONFIG_PROBE_FAILED", err, true)
	}
	timing.ProbedAt = time.Now().UTC()
	raw, err = json.Marshal(timing)
	if err != nil {
		return e.failed("CONFIG_STATE_FAILED", err, true)
	}
	if err = state.AtomicWrite(filepath.Join(e.directory(v), "timing.json"), raw); err != nil {
		return e.failed("CONFIG_STATE_FAILED", err, true)
	}
	j = e.journal
	j.Previous = j.Current
	j.Current = v
	j.Completed = v
	j.Flight = 0
	j.Phase = ""
	j.Pending = &pb.ConfigResultRequest{Version: v, Status: "APPLIED"}
	if err = e.save(j); err != nil {
		return e.failed("CONFIG_STATE_FAILED", err, true)
	}
	e.logDir.Store(s.LogDir)
	e.storeCacheDir(s.Values)
	e.storeFirewall(b)
	e.current.Store(&appliedIdentity{version: v, sha256: m.SHA256})
	if err = e.Store.SetApplied(v); err != nil {
		return err
	}
	return e.Flush(ctx)
}

// GC keeps the newest five directories plus current/rollback/in-flight references. / U-041。
func (e *Engine) GC() error {
	entries, err := os.ReadDir(filepath.Join(e.Store.Root, "bundles"))
	if err != nil {
		return err
	}
	var versions []uint64
	for _, entry := range entries {
		v, err := strconv.ParseUint(entry.Name(), 10, 63)
		if err != nil || v == 0 || strconv.FormatUint(v, 10) != entry.Name() {
			return fmt.Errorf("CONFIG_BUNDLE_ENTRY_INVALID")
		}
		info, err := entry.Info()
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			return fmt.Errorf("CONFIG_BUNDLE_ENTRY_UNSAFE")
		}
		versions = append(versions, v)
	}
	slices.Sort(versions)
	for i, v := range versions {
		if i >= len(versions)-5 || v == e.journal.Current || v == e.journal.Previous || v == e.journal.Flight {
			continue
		}
		if err = os.RemoveAll(e.directory(v)); err != nil {
			return err
		}
	}
	return syncDirectory(filepath.Join(e.Store.Root, "bundles"))
}
