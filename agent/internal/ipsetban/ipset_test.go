package ipsetban

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"cdn-go/pkg/firewallsetting"
)

type call struct {
	stdin string
	line  string
}

type fakeRunner struct {
	calls []call
	fail  func(line string) bool
}

func (f *fakeRunner) Run(_ context.Context, stdin string, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, call{stdin: stdin, line: line})
	if f.fail != nil && f.fail(line) {
		return []byte("secret 203.0.113.9"), errors.New("failed")
	}
	return nil, nil
}

func (f *fakeRunner) lines() []string {
	out := make([]string, len(f.calls))
	for i, c := range f.calls {
		out[i] = c.line
	}
	return out
}

func TestAvailableNeedsRootAndBothTools(t *testing.T) { // R-CC-02
	found := func(string) (string, error) { return "/bin/x", nil }
	missing := func(name string) (string, error) {
		if name == "ipset" {
			return "", errors.New("none")
		}
		return "/bin/x", nil
	}
	if !Available(0, found) || Available(1000, found) || Available(0, missing) {
		t.Fatal("kernel sets need root, ipset and iptables")
	}
}

func TestEnsureCreatesSetsAndRulesOnce(t *testing.T) { // R-CC-02
	runner := &fakeRunner{fail: func(line string) bool { return strings.HasPrefix(line, "iptables -C") }}
	m := &Manager{Runner: runner}
	if err := m.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(runner.lines(), "\n")
	for _, want := range []string{
		"ipset create -exist cdn_ban hash:net family inet timeout 0",
		"ipset create -exist cdn_black hash:net family inet",
		"iptables -I INPUT -m set --match-set cdn_ban src -j DROP",
		"iptables -I INPUT -m set --match-set cdn_black src -j DROP",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "ip6tables") || strings.Contains(joined, "cdn_ban6") {
		t.Fatal("IPv6 is off")
	}
	// The rules are present already: nothing is inserted twice.
	runner = &fakeRunner{}
	if err := (&Manager{Runner: runner, IPv6: true}).Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(runner.lines(), "\n")
	if strings.Contains(joined, " -I ") || !strings.Contains(joined, "ip6tables -C INPUT -m set --match-set cdn_ban6 src -j DROP") {
		t.Fatalf("unexpected rules:\n%s", joined)
	}
}

func TestCommandFailureNamesTheToolNotItsOutput(t *testing.T) { // security: no addresses in errors
	runner := &fakeRunner{fail: func(string) bool { return true }}
	err := (&Manager{Runner: runner}).Ensure(context.Background())
	if err == nil || strings.Contains(err.Error(), "203.0.113.9") || !strings.Contains(err.Error(), "ipset") {
		t.Fatalf("error %v", err)
	}
}

func TestAddBansBatchesPerFamilyAndSkipsBadEntries(t *testing.T) { // R-CC-02
	runner := &fakeRunner{}
	m := &Manager{Runner: runner, IPv6: true}
	err := m.AddBans(context.Background(), []Ban{
		{"203.0.113.9", 600}, {"2001:db8:1:2::/64", 60}, {"not an address", 60}, {"203.0.113.10", 0}, {"198.51.100.1; reboot", 60},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("calls %v", runner.lines())
	}
	if runner.calls[0].stdin != "add cdn_ban 203.0.113.9/32 timeout 600\n" ||
		runner.calls[1].stdin != "add cdn_ban6 2001:db8:1:2::/64 timeout 60\n" {
		t.Fatalf("restore input %q %q", runner.calls[0].stdin, runner.calls[1].stdin)
	}
	if runner.calls[0].line != "ipset restore -exist" {
		t.Fatalf("line %q", runner.calls[0].line)
	}
}

func TestIPv6BansAreIgnoredWithoutIPv6Support(t *testing.T) {
	runner := &fakeRunner{}
	if err := (&Manager{Runner: runner}).AddBans(context.Background(), []Ban{{"2001:db8::/64", 60}}); err != nil || len(runner.calls) != 0 {
		t.Fatalf("calls %v err %v", runner.calls, err)
	}
}

func TestRemoveLiftsOneBan(t *testing.T) { // R-CC-02
	runner := &fakeRunner{}
	m := &Manager{Runner: runner}
	if err := m.Remove(context.Background(), "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	if got := runner.lines()[0]; got != "ipset del -exist cdn_ban 203.0.113.9/32" {
		t.Fatal(got)
	}
	if err := m.Remove(context.Background(), "x; y"); err == nil {
		t.Fatal("invalid address accepted")
	}
}

// R-CC-02: a node that never switched to kernel bans has no set, and lifting a
// ban there succeeds; a real failure on an existing set still reports.
func TestRemoveWithoutKernelSets(t *testing.T) {
	missing := &fakeRunner{fail: func(string) bool { return true }}
	if err := (&Manager{Runner: missing}).Remove(context.Background(), "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	broken := &fakeRunner{fail: func(line string) bool { return strings.HasPrefix(line, "ipset del") }}
	if err := (&Manager{Runner: broken}).Remove(context.Background(), "203.0.113.9"); err == nil {
		t.Fatal("failure on an existing set was swallowed")
	}
}

func TestReplaceBlacklistSwapsInAFreshSet(t *testing.T) { // R-CC-02
	runner := &fakeRunner{}
	m := &Manager{Runner: runner}
	if err := m.ReplaceBlacklist(context.Background(), []string{"203.0.113.0/24", "198.51.100.7", "bad"}); err != nil {
		t.Fatal(err)
	}
	lines := runner.lines()
	want := []string{
		"ipset create -exist cdn_black_new hash:net family inet maxelem 1000000",
		"ipset flush cdn_black_new",
		"ipset restore -exist",
		"ipset swap cdn_black_new cdn_black",
		"ipset destroy cdn_black_new",
	}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Fatalf("lines %v", lines)
	}
	if runner.calls[2].stdin != "add cdn_black_new 203.0.113.0/24\nadd cdn_black_new 198.51.100.7/32\n" {
		t.Fatalf("stdin %q", runner.calls[2].stdin)
	}
}

type fakeEvents struct {
	events []Event
	err    error
	drains int
}

func (f *fakeEvents) DrainBans(context.Context, int) ([]Event, error) {
	f.drains++
	out := f.events
	f.events = nil
	return out, f.err
}

type fakeSets struct {
	ensured, replaced int
	lists             [][]string
	bans              []Ban
}

func (f *fakeSets) Ensure(context.Context) error { f.ensured++; return nil }
func (f *fakeSets) AddBans(_ context.Context, b []Ban) error {
	f.bans = append(f.bans, b...)
	return nil
}
func (f *fakeSets) ReplaceBlacklist(_ context.Context, l []string) error {
	f.replaced++
	f.lists = append(f.lists, l)
	return nil
}

func ccValue(mode string, black ...string) firewallsetting.CC {
	return firewallsetting.CC{Enabled: true, BlockMode: mode, Blacklist: black, Whitelist: []string{}, BanSeconds: 60, WhitelistSeconds: 600}
}

func TestWorkerDoesNothingWithoutKernelMode(t *testing.T) { // R-CC-02
	events, sets := &fakeEvents{}, &fakeSets{}
	w := &Worker{Events: events, Sets: sets, Firewall: func() (firewallsetting.CC, bool) { return ccValue("PAGE", "203.0.113.1"), true }}
	w.Step(context.Background())
	if sets.ensured != 0 || len(sets.bans) != 0 {
		t.Fatal("PAGE mode must not touch the kernel")
	}
	w.Firewall = func() (firewallsetting.CC, bool) { return firewallsetting.CC{}, false }
	w.Step(context.Background())
	if sets.ensured != 0 {
		t.Fatal("no settings, no kernel work")
	}
}

func TestWorkerSyncsBlacklistOnChangeAndInstallsBans(t *testing.T) { // R-CC-02
	events := &fakeEvents{events: []Event{{Network: "203.0.113.9", Seconds: 600, Kernel: true}, {Network: "203.0.113.10", Seconds: 600}}}
	sets := &fakeSets{}
	current := ccValue("IPSET", "203.0.113.1")
	w := &Worker{Events: events, Sets: sets, Firewall: func() (firewallsetting.CC, bool) { return current, true }}
	w.Step(context.Background())
	w.Step(context.Background())
	if sets.ensured != 1 || sets.replaced != 1 {
		t.Fatalf("ensured %d replaced %d: an unchanged list is not written again", sets.ensured, sets.replaced)
	}
	if len(sets.bans) != 1 || sets.bans[0] != (Ban{"203.0.113.9", 600}) {
		t.Fatalf("bans %v", sets.bans)
	}
	current = ccValue("IPSET", "203.0.113.1", "203.0.113.2")
	w.Step(context.Background())
	if sets.replaced != 2 || len(sets.lists[1]) != 2 {
		t.Fatalf("lists %v", sets.lists)
	}
	// Switching the kernel mode off empties the list once.
	current = ccValue("PAGE", "203.0.113.1")
	w.Step(context.Background())
	if sets.replaced != 3 || len(sets.lists[2]) != 0 {
		t.Fatalf("lists %v", sets.lists)
	}
	w.Step(context.Background())
	if sets.replaced != 3 {
		t.Fatal("an empty list is not written again")
	}
}

func TestWorkerReportsErrorsAndKeepsRunning(t *testing.T) {
	var seen []error
	w := &Worker{Events: &fakeEvents{err: errors.New("down")}, Sets: &fakeSets{}, Report: func(err error) { seen = append(seen, err) },
		Firewall: func() (firewallsetting.CC, bool) { return ccValue("IPSET"), true }}
	w.Step(context.Background())
	if len(seen) != 1 {
		t.Fatalf("seen %v", seen)
	}
}

func TestControlRefusesUnsafeDirectory(t *testing.T) { // security: same rule as the usage socket
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Control{Directory: dir}).DrainBans(context.Background(), 5); err == nil || !strings.Contains(err.Error(), "UNSAFE") {
		t.Fatalf("err %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Control{Directory: dir}).DrainBans(context.Background(), 5); err == nil || !strings.Contains(err.Error(), "UNAVAILABLE") {
		t.Fatalf("err %v", err)
	}
}

func TestControlTalksHTTPOverTheUnixSocket(t *testing.T) { // R-CC-02
	dir, err := os.MkdirTemp("", "fw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err = os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", filepath.Join(dir, "mh.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		for {
			conn, e := listener.Accept()
			if e != nil {
				return
			}
			buf := make([]byte, 4096)
			n, _ := conn.Read(buf)
			body := `{"bans":[{"network":"203.0.113.9","seconds":600,"site":"7","rule":"r","at":5}]}`
			if strings.Contains(string(buf[:n]), "unban") {
				body = `{"unbanned":true}`
			}
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\nConnection: close\r\n\r\n" + body))
			_ = conn.Close()
		}
	}()
	c := &Control{Directory: dir}
	events, err := c.DrainBans(context.Background(), 10)
	if err != nil || len(events) != 1 || events[0].Network != "203.0.113.9" || events[0].Seconds != 600 {
		t.Fatalf("events %v err %v", events, err)
	}
	if err = c.Unban(context.Background(), "7", "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
}

type fakeSink struct {
	sent [][]Event
	err  error
}

func (f *fakeSink) Send(_ context.Context, bans []Event) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, slices.Clone(bans))
	return nil
}

func reportingWorker(events *fakeEvents, sink *fakeSink, clock *time.Time) *Worker {
	return &Worker{Events: events, Sink: sink, Now: func() time.Time { return *clock },
		Firewall: func() (firewallsetting.CC, bool) { return firewallsetting.CC{}, false }}
}

func TestM707BansAreReportedWithoutKernelSetsOrFirewallSettings(t *testing.T) { // §9.12 封禁事件上报
	clock := time.Unix(1000, 0)
	events := &fakeEvents{events: []Event{{Network: "203.0.113.9", IP: "203.0.113.9", Seconds: 600, Site: "7", Rule: "r1", At: 1000}}}
	sink := &fakeSink{}
	w := reportingWorker(events, sink, &clock)
	w.Step(context.Background())
	if len(sink.sent) != 0 {
		t.Fatal("a ban waits for the rest of the batch for a few seconds")
	}
	clock = clock.Add(FlushAfter)
	w.Step(context.Background())
	if len(sink.sent) != 1 || len(sink.sent[0]) != 1 || sink.sent[0][0].Site != "7" {
		t.Fatalf("sent %v", sink.sent)
	}
	w.Step(context.Background())
	if len(sink.sent) != 1 {
		t.Fatal("a reported ban is not sent again")
	}
}

func TestM707FullBatchGoesOutAtOnceAndFailureKeepsBansForRetry(t *testing.T) {
	clock := time.Unix(1000, 0)
	batch := make([]Event, MaxBatch)
	for i := range batch {
		batch[i] = Event{Network: "203.0.113.9", IP: "203.0.113.9", Seconds: 60}
	}
	events := &fakeEvents{events: batch}
	sink := &fakeSink{err: errors.New("master down")}
	var seen []error
	w := reportingWorker(events, sink, &clock)
	w.Report = func(err error) { seen = append(seen, err) }
	w.Step(context.Background())
	w.Step(context.Background())
	if len(w.pending) != MaxBatch || len(seen) != 1 {
		t.Fatalf("pending %d, errors told %d: a failure keeps the bans and is told once", len(w.pending), len(seen))
	}
	sink.err = nil
	w.Step(context.Background())
	if len(sink.sent) != 1 || len(sink.sent[0]) != MaxBatch || len(w.pending) != 0 {
		t.Fatalf("sent %d pending %d", len(sink.sent), len(w.pending))
	}
}

func TestM707PendingBansAreBounded(t *testing.T) {
	clock := time.Unix(1000, 0)
	sink := &fakeSink{err: errors.New("master down")}
	w := reportingWorker(&fakeEvents{}, sink, &clock)
	for range MaxPending/MaxBatch + 3 {
		w.queue(make([]Event, MaxBatch))
	}
	if len(w.pending) != MaxPending {
		t.Fatalf("pending %d", len(w.pending))
	}
}

func TestM707NothingIsDrainedBeforeTheNodeHasAConfiguration(t *testing.T) {
	clock := time.Unix(1000, 0)
	events := &fakeEvents{}
	w := reportingWorker(events, &fakeSink{}, &clock)
	w.Enabled = func() bool { return false }
	w.Step(context.Background())
	if events.drains != 0 {
		t.Fatal("no socket to ask yet")
	}
}
