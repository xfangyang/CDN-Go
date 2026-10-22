//go:build integration

// TEST ONLY native process supervisor. This executable is never packaged or used by the production installer.
package main

import (
	"cdn-go/agent/internal/app"
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/state"
	"cdn-go/agent/internal/upgrade"
	"cdn-go/pkg/crypto"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var version = "1.9.0"

func pidFile(cfg config.Config, part string) string {
	return filepath.Join(cfg.Root, "state", part+".pid")
}
func readPID(path string) int {
	raw, e := os.ReadFile(path)
	if e != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	return pid
}
func alive(pid int) bool {
	if pid <= 0 || syscall.Kill(pid, 0) != nil {
		return false
	}
	raw, e := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return e == nil && !strings.Contains(string(raw), ") Z ")
}
func start(cfg config.Config, binary string, args ...string) (int, error) {
	logfile, e := os.OpenFile(filepath.Join(cfg.Root, "state", "TEST-ONLY-process.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return 0, e
	}
	defer func() {
		if e := logfile.Close(); e != nil {
			log.Printf("TEST ONLY close process log: %v", e)
		}
	}()
	c := exec.Command(binary, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Stdout = logfile
	c.Stderr = logfile
	if e = c.Start(); e != nil {
		return 0, e
	}
	pid := c.Process.Pid
	go func() {
		if e := c.Wait(); e != nil {
			log.Printf("TEST ONLY child exited: %v", e)
		}
	}()
	return pid, nil
}
func launch(ctx context.Context, cfg config.Config, j *upgrade.Journal) error {
	if alive(readPID(pidFile(cfg, "helper"))) {
		return nil
	}
	previous := filepath.Join(cfg.Root, "upgrades", strconv.FormatUint(j.Payload.TargetID, 10), "previous")
	pid, e := start(cfg, previous, "--helper", "--config", j.ConfigPath)
	if e != nil {
		return e
	}
	return state.AtomicWrite(pidFile(cfg, "helper"), []byte(strconv.Itoa(pid)))
}

type processRuntime struct {
	cfg  config.Config
	path string
}

func (r processRuntime) Restart(ctx context.Context) error {
	pid := readPID(pidFile(r.cfg, "daemon"))
	if alive(pid) {
		if e := syscall.Kill(pid, syscall.SIGTERM); e != nil {
			return e
		}
	}
	end := time.Now().Add(10 * time.Second)
	for alive(pid) {
		if time.Now().After(end) {
			return fmt.Errorf("TEST ONLY old process did not stop")
		}
		time.Sleep(20 * time.Millisecond)
	}
	crash := filepath.Join(r.cfg.Root, "TEST-ONLY-crash-after-switch")
	if _, stat := os.Stat(crash); stat == nil {
		if e := os.Remove(crash); e != nil {
			return e
		}
		if _, e := start(r.cfg, filepath.Join(r.cfg.Root, "bin/cdn-agent"), "--delay-start", "--config", r.path); e != nil {
			return e
		}
		return syscall.Kill(os.Getpid(), syscall.SIGKILL)
	}
	pid, e := start(r.cfg, filepath.Join(r.cfg.Root, "bin/cdn-agent"), "--config", r.path)
	if e != nil {
		return e
	}
	end = time.Now().Add(10 * time.Second)
	for readPID(pidFile(r.cfg, "daemon")) != pid {
		if !alive(pid) {
			return upgrade.ErrServiceFailed
		}
		if time.Now().After(end) {
			return fmt.Errorf("TEST ONLY new process did not initialize")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}
func (r processRuntime) Ready(cfg config.Config, j upgrade.Journal, v string) error {
	if !alive(readPID(pidFile(cfg, "daemon"))) {
		return upgrade.ErrServiceFailed
	}
	return upgrade.CheckReady(cfg, j, v)
}
func run() error {
	path := flag.String("config", "", "TEST ONLY config")
	show := flag.Bool("version", false, "version")
	helper := flag.Bool("helper", false, "TEST ONLY independent recovery")
	delay := flag.Bool("delay-start", false, "TEST ONLY allow injected SIGKILL to precede candidate recovery")
	flag.Parse()
	if *show {
		fmt.Println(version)
		return nil
	}
	if *delay {
		time.Sleep(time.Second)
	}
	cfg, e := config.Load(*path)
	if e != nil {
		return e
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if *helper {
		raw, e := crypto.ReadPrivateFile(filepath.Join(cfg.Root, "conf/credential"), 32)
		if e != nil {
			return e
		}
		defer clear(raw)
		identity, e := crypto.ReadPrivateFile(filepath.Join(cfg.Root, "state/identity.json"), 8192)
		if e != nil {
			return e
		}
		var i state.Identity
		if e = json.Unmarshal(identity, &i); e != nil {
			return e
		}
		h, e := client.NewHTTP(cfg)
		if e != nil {
			return e
		}
		defer h.CloseIdleConnections()
		c := &client.Client{HTTP: h, BaseURL: cfg.MasterURL, NodeID: i.NodeID, Credential: raw, Now: time.Now}
		return (&upgrade.Runner{Config: cfg, Client: c, Runtime: processRuntime{cfg, *path}, Report: func(e error) { log.Print(e) }}).Run(ctx)
	}
	if e = os.MkdirAll(filepath.Join(cfg.Root, "state"), 0700); e != nil {
		return e
	}
	if e = state.AtomicWrite(pidFile(cfg, "daemon"), []byte(strconv.Itoa(os.Getpid()))); e != nil {
		return e
	}
	if _, e = os.Stat(filepath.Join(cfg.Root, "TEST-ONLY-fail-"+version)); e == nil {
		return fmt.Errorf("TEST ONLY candidate startup failure")
	}
	token := os.Getenv("CDN_AGENT_INSTALL_TOKEN")
	if e = os.Unsetenv("CDN_AGENT_INSTALL_TOKEN"); e != nil {
		return e
	}
	return (&app.App{Config: cfg, ConfigPath: *path, Version: version, Token: token, LaunchUpgrade: launch, Report: func(e error) { log.Print(e) }}).Run(ctx)
}
func main() {
	if e := run(); e != nil {
		log.Print(e)
		os.Exit(1)
	}
}
