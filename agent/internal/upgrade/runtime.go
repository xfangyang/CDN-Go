package upgrade

import (
	"cdn-go/agent/internal/config"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Runtime interface {
	Restart(context.Context) error
	Ready(config.Config, Journal, string) error
}
type Systemd struct{}

var ErrServiceFailed = errors.New("AGENT_UPGRADE_SERVICE_FAILED")

func (Systemd) Restart(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if e := exec.CommandContext(ctx, "systemctl", "restart", "cdn-agent.service").Run(); e != nil {
		return fmt.Errorf("AGENT_UPGRADE_SERVICE_RESTART_FAILED: %w", e)
	}
	return nil
}
func CheckReady(cfg config.Config, j Journal, v string) error { return ready(cfg, j, v) }
func (Systemd) Ready(cfg config.Config, j Journal, v string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, e := exec.CommandContext(ctx, "systemctl", "show", "cdn-agent.service", "--property=ActiveState", "--value").Output()
	if e != nil {
		return fmt.Errorf("AGENT_UPGRADE_SERVICE_STATE_UNKNOWN: %w", e)
	}
	if strings.TrimSpace(string(raw)) == "failed" {
		return ErrServiceFailed
	}
	return CheckReady(cfg, j, v)
}

// Launch creates a separate systemd service. Restarting cdn-agent cannot kill its only recovery executor.
func Launch(ctx context.Context, cfg config.Config, j *Journal) error {
	if j == nil || j.Phase == "DONE" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	unit := "cdn-agent-upgrade-" + strconv.FormatUint(j.Payload.TargetID, 10) + ".service"
	// A recovery unit that systemd gave up on refuses to start again until its failure is
	// cleared, which would leave the upgrade unfinished for good. Fails when there is no unit. / R-NODE-07
	_ = exec.CommandContext(ctx, "systemctl", "reset-failed", unit).Run()
	output, e := exec.CommandContext(ctx, "systemctl", "show", unit, "--property=LoadState", "--value").Output()
	if e != nil {
		return fmt.Errorf("AGENT_UPGRADE_SYSTEMD_REQUIRED: %w", e)
	}
	if strings.TrimSpace(string(output)) == "loaded" {
		return exec.CommandContext(ctx, "systemctl", "start", unit).Run()
	}
	recovery := filepath.Join(jobDirectory(cfg, *j), "previous")
	if e := exec.CommandContext(ctx, "systemd-run", "--quiet", "--unit="+unit, "--property=Restart=on-failure", "--property=RestartSec=1", recovery, "--upgrade-recover", "--config", j.ConfigPath).Run(); e != nil {
		return fmt.Errorf("AGENT_UPGRADE_RECOVERY_LAUNCH_FAILED: %w", e)
	}
	return nil
}
func RecoverLauncher(ctx context.Context, cfg config.Config) error {
	return ResumeWithLauncher(ctx, cfg, Launch)
}
func ResumeWithLauncher(ctx context.Context, cfg config.Config, launch func(context.Context, config.Config, *Journal) error) error {
	j, e := load(cfg)
	if e != nil {
		return e
	}
	if j == nil || j.Phase == "DONE" {
		return nil
	}
	return launch(ctx, cfg, j)
}
