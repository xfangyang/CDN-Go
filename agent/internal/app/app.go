package app

import (
	"bytes"
	"cdn-go/agent/internal/apply"
	"cdn-go/agent/internal/assets"
	"cdn-go/agent/internal/ccpool"
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/crawlerverify"
	"cdn-go/agent/internal/ipsetban"
	"cdn-go/agent/internal/metering"
	"cdn-go/agent/internal/metrics"
	"cdn-go/agent/internal/registration"
	"cdn-go/agent/internal/render"
	"cdn-go/agent/internal/spool"
	"cdn-go/agent/internal/state"
	"cdn-go/agent/internal/tasks"
	"cdn-go/agent/internal/unblock"
	"cdn-go/agent/internal/uninstaller"
	"cdn-go/agent/internal/upgrade"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/firewallsetting"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"sync/atomic"
	"time"
)

var openRestyVersion = regexp.MustCompile(`openresty/([0-9]+\.[0-9]+\.[0-9]+\.[0-9]+)`)

type App struct {
	Config           config.Config
	ConfigPath       string
	LaunchUpgrade    func(context.Context, config.Config, *upgrade.Journal) error
	Version          string
	PrepareOnly      bool
	RegisterOnly     bool
	Repair           bool
	Token            string
	Report           func(error)
	Sample           func(context.Context, string) (*pb.Metrics, error)
	OnDesiredVersion func(uint64)
}

func (a *App) report(err error) {
	if a.Report != nil {
		a.Report(err)
	}
}
func localIPs() ([]string, error) {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	values := map[string]bool{}
	for _, address := range addresses {
		ip, _, err := net.ParseCIDR(address.String())
		if err != nil {
			return nil, err
		}
		values[ip.String()] = true
	}
	result := make([]string, 0, len(values))
	for ip := range values {
		result = append(result, ip)
	}
	sort.Strings(result)
	return result, nil
}

// version reads "openresty -V": the release and whether QUIC was compiled in.
func version(ctx context.Context, binary string) (string, bool, error) {
	command := exec.CommandContext(ctx, binary, "-V")
	raw, err := command.CombinedOutput()
	if err != nil {
		return "", false, fmt.Errorf("AGENT_OPENRESTY_VERSION_UNAVAILABLE")
	}
	match := openRestyVersion.FindSubmatch(raw)
	if len(match) != 2 {
		return "", false, fmt.Errorf("AGENT_OPENRESTY_VERSION_INVALID")
	}
	return string(match[1]), hasHTTP3(raw), nil
}

// hasHTTP3 reports an OpenResty built with the QUIC module. / M6-03 A3
func hasHTTP3(versionOutput []byte) bool {
	return bytes.Contains(versionOutput, []byte("--with-http_v3_module"))
}

// kernelBans is whether this host can drop banned clients in the kernel (root, ipset, iptables). / M7-04
var kernelBans = ipsetban.Available(os.Geteuid(), exec.LookPath)

func kernelManager() *ipsetban.Manager {
	return &ipsetban.Manager{Runner: ipsetban.ExecRunner{}, IPv6: ipsetban.HasIPv6Tables(exec.LookPath)}
}

// kernelSets is nil on a host without kernel sets (a nil interface, not a nil manager).
func kernelSets() ipsetban.Sets { return kernelManager() }

func kernelRemover() unblock.Kernel {
	if !kernelBans {
		return nil
	}
	return kernelManager()
}

// banSink reports the bans to the master. / M7-07
type banSink struct{ c *client.Client }

func (s banSink) Send(ctx context.Context, bans []ipsetban.Event) error {
	request := &pb.EventsRequest{Bans: make([]*pb.BanEvent, 0, len(bans))}
	for _, ban := range bans {
		request.Bans = append(request.Bans, &pb.BanEvent{Ip: ban.IP, Network: ban.Network, Site: ban.Site, RuleRef: ban.Rule,
			Seconds: uint32(max(ban.Seconds, 0)), BannedAt: ban.At})
	}
	_, err := s.c.Events(ctx, request)
	return err
}

// libinjectionReady says whether the runtime package carries libinjection, which the WAF needs for
// SQL injection and XSS detection; set once at start-up. / M7-10
var libinjectionReady atomic.Bool

// geoReady and tlsFingerprintReady say which request facts the node can give the rules; the
// master refuses to publish rules that need a missing one. Set once at start-up. / R-CC-06, R-CC-07
var geoReady, tlsFingerprintReady atomic.Bool

// hasGeo checks the region database this Agent carries.
func hasGeo() bool {
	_, err := assets.Geo()
	return err == nil
}

// hasTLSFingerprint looks for the patched ClientHello accessor in the OpenResty binary.
func hasTLSFingerprint(binary string) bool {
	raw, err := os.ReadFile(binary)
	return err == nil && bytes.Contains(raw, []byte("ngx_http_cdn_ffi_client_hello"))
}

// hasLibinjection looks for the shared library where the node's Lua loads it from.
func hasLibinjection(binary string) bool {
	home, err := apply.RuntimeHome(binary)
	if err != nil {
		return false
	}
	info, err := os.Stat(filepath.Join(home, "lib", "libinjection.so.4"))
	return err == nil && info.Mode().IsRegular()
}

// siteCapabilities lists what this Agent renders; HTTP/3 only with a QUIC build.
func siteCapabilities(http3 bool, base ...string) []string {
	if kernelBans {
		base = append(base, ipsetban.Capability)
	}
	out := append(base, configbundle.L2Capability, configbundle.PackageConnectionLimitCapability,
		configbundle.OriginPoolCapability, configbundle.SiteHTTPSCapability, configbundle.SiteAdvancedCapability,
		configbundle.SiteTransferCapability, configbundle.OriginHealthCapability, configbundle.OriginTuningCapability,
		configbundle.SiteTLSCapability, configbundle.StreamCapability, configbundle.SiteAccessControlCapability, firewallsetting.Capability,
		configbundle.WAFCapability, configbundle.SliceCapability)
	if libinjectionReady.Load() {
		out = append(out, configbundle.WAFLibinjectionCapability)
	}
	if geoReady.Load() {
		out = append(out, configbundle.GeoRegionCapability)
	}
	if tlsFingerprintReady.Load() {
		out = append(out, configbundle.TLSFingerprintCapability)
	}
	if http3 {
		out = append(out, configbundle.HTTP3Capability)
	}
	return out
}
func (a *App) Run(ctx context.Context) (err error) {
	if err = a.Config.Validate(); err != nil {
		return err
	}
	libinjectionReady.Store(hasLibinjection(a.Config.OpenRestyBinary))
	geoReady.Store(hasGeo())
	tlsFingerprintReady.Store(hasTLSFingerprint(a.Config.OpenRestyBinary))
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return fmt.Errorf("AGENT_SUPPORTED_PLATFORM_REQUIRED")
	}
	store, err := state.Open(a.Config.Root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	current, err := store.Load()
	if err != nil {
		return err
	}
	if current == nil {
		if _, e := os.Lstat("/etc/systemd/system/cdn-agent.service"); e == nil {
			return fmt.Errorf("AGENT_EXISTING_SYSTEMD_UNIT")
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
	}
	hostname, err := os.Hostname()
	if err != nil {
		return err
	}
	ips, err := localIPs()
	if err != nil {
		return err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	edgeVersion, http3, err := version(probeCtx, a.Config.OpenRestyBinary)
	cancel()
	if err != nil {
		return err
	}
	template := &pb.RegisterRequest{InstallToken: a.Token, Hostname: hostname, MainIp: a.Config.MainIP, Ips: ips, Os: runtime.GOOS, Arch: runtime.GOARCH, AgentVersion: a.Version, OpenrestyVersion: edgeVersion, Capabilities: siteCapabilities(http3, "config.apply.v1", "nginx-settings-v1"), SupportedSchemaVersions: []uint32{1, 2}}
	identity, pending, err := store.Prepare(template, a.Repair)
	if err != nil {
		return err
	}
	a.Token = ""
	if a.PrepareOnly {
		return nil
	}
	httpClient, err := client.NewHTTP(a.Config)
	if err != nil {
		return err
	}
	defer httpClient.CloseIdleConnections()
	c := &client.Client{HTTP: httpClient, BaseURL: a.Config.MasterURL, Now: time.Now}
	if pending != nil {
		defer clear(pending.Credential)
		if err = registration.Register(ctx, store, identity, pending, c, a.report); err != nil {
			return err
		}
		pending.InstallToken = ""
	}
	credential, err := store.Credential()
	if err != nil {
		return err
	}
	defer clear(credential)
	if a.RegisterOnly {
		return nil
	}
	c.NodeID = identity.NodeID
	c.Credential = credential
	engine, err := apply.New(a.Config, store, identity, c)
	if err != nil {
		return err
	}
	if err = engine.Recover(ctx); err != nil {
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			return nil
		}
		return err
	}
	launch := a.LaunchUpgrade
	if launch == nil {
		launch = upgrade.Launch
	}
	if err = upgrade.ResumeWithLauncher(ctx, a.Config, launch); err != nil {
		return err
	}
	groupCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	spooled, err := spool.Open(filepath.Join(a.Config.Root, "usage-spool"), identity.NodeID, identity.InstallationID)
	if err != nil {
		return err
	}
	runtimeMeter := &metering.LocalSource{Directory: filepath.Join(a.Config.EdgeRoot, "run")}
	meter := &metering.Worker{Source: runtimeMeter, Spool: spooled, Reporter: c, Now: time.Now, Report: a.report, Enabled: func() bool { return engine.Current() != 0 }}
	done := make(chan error, 7)
	go func() { done <- a.heartbeats(groupCtx, c, engine, edgeVersion, http3, runtimeMeter) }()
	go func() { done <- a.poll(groupCtx, c, store, engine) }()
	go func() { done <- meter.Run(groupCtx) }()
	go func() { done <- a.esCredentials(groupCtx, c, store, engine.LogDirectory) }()
	// M7-02: image challenges for CC rules, prepared under the cache directory.
	go func() { done <- (&ccpool.Pool{}).Run(groupCtx, workerDataDirectory(engine), 0, a.report) }()
	// M7-04: search engine crawlers named in the User-Agent are checked by DNS (R-CC-08).
	go func() {
		done <- (&crawlerverify.Worker{Node: crawlerverify.ControlNode{Control: &ipsetban.Control{Directory: filepath.Join(a.Config.EdgeRoot, "run")}},
			Resolver: net.DefaultResolver, Report: a.report, Enabled: func() bool { return engine.Current() != 0 }}).Run(groupCtx)
	}()
	// M7-04 and M7-07: every ban the node queued is reported to the master; with kernel sets the
	// ones marked for it and the global blacklist go into the kernel too.
	worker := &ipsetban.Worker{Events: &ipsetban.Control{Directory: filepath.Join(a.Config.EdgeRoot, "run")},
		Sink: banSink{c}, Firewall: engine.Firewall, Report: a.report, Enabled: func() bool { return engine.Current() != 0 }}
	if kernelBans {
		worker.Sets = kernelSets()
	}
	go func() { done <- worker.Run(groupCtx) }()
	err = <-done
	cancel()
	other := <-done
	third := <-done
	fourth := <-done
	fifth := <-done
	sixth := <-done
	seventh := <-done
	if ctx.Err() != nil {
		return nil
	}
	return errors.Join(err, other, third, fourth, fifth, sixth, seventh)
}

// workerDataDirectory reports where workers read the challenge pool and ACME tokens; it is empty
// until the first configuration has been applied (the cache directory is not known before).
func workerDataDirectory(engine *apply.Engine) func() string {
	return func() string {
		if dir := engine.CacheDirectory(); dir != "" {
			return render.WorkerDataDirectory(dir)
		}
		return ""
	}
}

func (a *App) heartbeats(ctx context.Context, c *client.Client, engine *apply.Engine, edgeVersion string, http3 bool, runtimeMeter *metering.LocalSource) error {
	sample := a.Sample
	if sample == nil {
		sample = metrics.New().Collect
	}
	ticker := time.NewTicker(agentproto.HeartbeatInterval)
	defer ticker.Stop()
	refreshed := !a.Config.ManagedServices
	for {
		if !refreshed {
			refreshed = a.refreshUninstaller()
		}
		sampleCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		metrics, err := sample(sampleCtx, a.Config.Root)
		if err == nil {
			req := &pb.HeartbeatRequest{Capabilities: siteCapabilities(http3, "config.apply.v1", "nginx-settings-v1", "agent.upgrade.v1"), SupportedSchemaVersions: []uint32{1, 2}, Metrics: metrics, AgentVersion: a.Version, OpenrestyVersion: edgeVersion}
			a.samplePackageActivity(sampleCtx, engine, runtimeMeter, req)
			_, err = c.Heartbeat(sampleCtx, req)
			if err == nil {
				active, e := upgrade.Active(a.Config)
				err = e
				if err == nil && active {
					err = engine.CheckHealth(sampleCtx)
					if err == nil {
						err = upgrade.MarkHealthy(a.Config, a.Version, c.NodeID)
					} else {
						err = errors.Join(err, upgrade.MarkHealth(a.Config, a.Version, c.NodeID, false))
					}
				}
			}
		}
		cancel()
		if err != nil && ctx.Err() == nil {
			a.report(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// refreshUninstaller brings the local uninstall program to this version once the
// version is settled; while an upgrade can still roll back it reports false and the
// next heartbeat asks again. A failure is reported once per process. / R-NODE-07
func (a *App) refreshUninstaller() bool {
	active, err := upgrade.Active(a.Config)
	if err == nil && active {
		return false
	}
	if err == nil {
		err = uninstaller.Sync(a.Config.Root)
	}
	if err != nil {
		a.report(err)
	}
	return true
}

func (a *App) samplePackageActivity(ctx context.Context, engine *apply.Engine, meter *metering.LocalSource, req *pb.HeartbeatRequest) {
	revision := engine.RuntimeRevision()
	version, digest := engine.AppliedIdentity()
	req.AppliedVersion = version
	if version == 0 || revision%2 != 0 {
		return
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < 2*time.Second {
		return
	}
	sampleCtx, cancel := context.WithTimeout(ctx, time.Second)
	activity, err := meter.PackageActivity(sampleCtx, version, digest)
	cancel()
	if err != nil && ctx.Err() == nil {
		a.report(err)
	}
	current, currentDigest := engine.AppliedIdentity()
	req.AppliedVersion = current
	if activity == nil || revision != engine.RuntimeRevision() || version != current || digest != currentDigest {
		return
	}
	req.PackageActivity = activity
	raw, err := agentproto.Encode(req)
	defer clear(raw)
	if err != nil || len(raw) > agentproto.MaxBodyBytes {
		req.PackageActivity = nil
		if err == nil {
			err = fmt.Errorf("PACKAGE_ACTIVITY_HEARTBEAT_TOO_LARGE")
		}
		a.report(err)
	}
}

func (a *App) poll(ctx context.Context, c *client.Client, store *state.Store, engine *apply.Engine) error {
	var known uint64
	for {
		err := engine.Flush(ctx)
		if err == nil {
			err = tasks.Flush(ctx, store, c)
		}
		if err == nil {
			var response *pb.PollTasksResponse
			response, err = c.Poll(ctx, known)
			if err == nil {
				if response.DesiredVersion != known {
					known = response.DesiredVersion
					if a.OnDesiredVersion != nil {
						a.OnDesiredVersion(known)
					}
					err = engine.Apply(ctx, known)
				}
				for _, task := range response.Tasks {
					if err != nil {
						break
					}
					if task.Type == "UPGRADE_AGENT" {
						err = a.upgradeTask(ctx, store, c, task)
					} else {
						err = (&tasks.Executor{CacheDir: engine.CacheDirectory, ACMEDir: filepath.Join(workerDataDirectory(engine)(), "acme"),
							Node: &ipsetban.Control{Directory: filepath.Join(a.Config.EdgeRoot, "run")}, Kernel: kernelRemover()}).Handle(ctx, store, c, task)
					}
					if err != nil {
						break
					}
				}
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			a.report(err)
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
}

func (a *App) upgradeTask(ctx context.Context, store *state.Store, c *client.Client, t *pb.NodeTask) error {
	j, e := upgrade.Prepare(ctx, a.Config, a.ConfigPath, a.Version, c.NodeID, t)
	if e == nil {
		launch := a.LaunchUpgrade
		if launch == nil {
			launch = upgrade.Launch
		}
		e = launch(ctx, a.Config, j)
	}
	if e == nil {
		return nil
	}
	a.report(e)
	// The master records any failed upgrade task as UPGRADE_PREPARE_FAILED; the code sent must be one the protocol accepts. / R-NODE-07
	if e = store.SaveResult(&pb.TaskResultRequest{Id: t.Id, LeaseRevision: t.LeaseRevision, ErrorCode: "TASK_EXECUTION_FAILED"}); e != nil {
		return e
	}
	return tasks.Flush(ctx, store, c)
}
