package upgrade

import (
	"cdn-go/agent/internal/artifacts"
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/installation"
	"cdn-go/agent/internal/ownership"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentupgrade"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"
)

type Reporter interface {
	UpgradeStatus(context.Context, *pb.UpgradeStatusRequest) (*pb.UpgradeStatusResponse, error)
}
type Runner struct {
	Config   config.Config
	Client   *client.Client
	Reporter Reporter
	Runtime  Runtime
	Now      func() time.Time
	Interval time.Duration
	Report   func(error)
}

func (r *Runner) request(ctx context.Context, j Journal, stage string) (*pb.UpgradeStatusResponse, error) {
	v := j.Payload.Source
	if stage == "HEALTHY" {
		v = j.Payload.Version
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return r.Reporter.UpgradeStatus(ctx, &pb.UpgradeStatusRequest{TargetId: j.Payload.TargetID, TaskId: j.TaskID, LeaseRevision: j.Revision, Stage: stage, Version: v, LocalHealthy: stage == "HEALTHY"})
}

// refusedForGood tells a refusal that no retry will change from one that may pass later.
func refusedForGood(err error) bool {
	var f *client.Failure
	return errors.As(err, &f) && slices.Contains([]string{"NODE_UPGRADE_LEASE_LOST", "NODE_UPGRADE_VERSION_CHANGED", "NODE_UPGRADE_NOT_FOUND"}, f.Code)
}

func (r *Runner) wait(ctx context.Context) error {
	t := time.NewTimer(r.Interval)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
func (r *Runner) report(e error) {
	if e != nil && r.Report != nil {
		r.Report(e)
	}
}
func (r *Runner) Run(ctx context.Context) (err error) {
	if r.Now == nil {
		r.Now = func() time.Time { return time.Now().UTC() }
	}
	if r.Interval == 0 {
		r.Interval = 5 * time.Second
	}
	if r.Runtime == nil {
		r.Runtime = Systemd{}
	}
	if r.Reporter == nil {
		r.Reporter = r.Client
	}
	if r.Config.ManagedServices {
		if e := os.Setenv(ownership.Environment, filepath.Join(r.Config.Root, "install/ownership.json")); e != nil {
			return e
		}
	}
	if e := r.Config.Validate(); e != nil {
		return e
	}
	lockPath := filepath.Join(directory(r.Config), "recovery.lock")
	_, priorLock := os.Lstat(lockPath)
	f, e := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return fmt.Errorf("AGENT_UPGRADE_RECOVERY_ALREADY_RUNNING")
	}
	defer func() { err = errors.Join(err, syscall.Flock(int(f.Fd()), syscall.LOCK_UN)) }()
	if errors.Is(priorLock, os.ErrNotExist) {
		if e = ownership.Record(lockPath, false, true); e != nil {
			return e
		}
	}
	j, e := load(r.Config)
	if e != nil || j == nil {
		return errors.Join(e, fmt.Errorf("AGENT_UPGRADE_JOURNAL_REQUIRED"))
	}
	if j.Phase == "DONE" {
		return nil
	}
	if j.Phase == "SWITCHING" || j.Phase == "SWITCHED" {
		j.Phase = "ROLLING_BACK"
		if e = save(r.Config, *j); e != nil {
			return e
		}
	}
	if j.Phase == "PREPARED" {
		response, e := r.request(ctx, *j, "STARTED")
		if refusedForGood(e) {
			// Nothing has been replaced yet. An attempt the master will never accept is
			// dropped; left in place it would refuse every later upgrade. / R-NODE-07
			r.report(e)
			j.Phase = "DONE"
			return save(r.Config, *j)
		}
		if e != nil {
			return e
		}
		if response.Action == "CANCEL" || response.Action == "COMPLETE" {
			j.Phase = "DONE"
			return save(r.Config, *j)
		}
		if response.Action == "ROLLBACK" {
			j.Phase = "ROLLING_BACK"
		} else {
			if response.ExecutionDeadline == nil || !response.ExecutionDeadline.IsValid() {
				return fmt.Errorf("AGENT_UPGRADE_DEADLINE_REQUIRED")
			}
			j.Deadline = response.ExecutionDeadline.AsTime()
			j.LastAck = r.Now()
			if e = save(r.Config, *j); e != nil {
				return e
			}
			e = r.installWithLease(ctx, j)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e != nil {
				r.report(e)
				j.Phase = "ROLLING_BACK"
			} else {
				j.Phase = "SWITCHED"
			}
		}
		if e = save(r.Config, *j); e != nil {
			return e
		}
	}
	lastAck := j.LastAck
	if lastAck.IsZero() {
		lastAck = j.RestartedAt
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if j.Phase == "ROLLING_BACK" || j.Phase == "ROLLED_BACK" {
			return r.rollback(ctx, j)
		}
		if j.Phase == "SWITCHED" {
			if !r.Now().Before(j.Deadline) {
				j.Phase = "ROLLING_BACK"
				if e = save(r.Config, *j); e != nil {
					return e
				}
				continue
			}
			readyErr := r.Runtime.Ready(r.Config, *j, j.Payload.Version)
			if errors.Is(readyErr, ErrServiceFailed) {
				j.Phase = "ROLLING_BACK"
				if e = save(r.Config, *j); e != nil {
					return e
				}
				continue
			}
			if readyErr == nil {
				j.Phase = "HEALTHY"
				if e = save(r.Config, *j); e != nil {
					return e
				}
			}
			if !r.Now().Before(j.Deadline) && j.Phase != "HEALTHY" {
				j.Phase = "ROLLING_BACK"
				if e = save(r.Config, *j); e != nil {
					return e
				}
				continue
			}
		}
		stage := "STARTED"
		if j.Phase == "HEALTHY" {
			stage = "HEALTHY"
			if e = r.Runtime.Ready(r.Config, *j, j.Payload.Version); e != nil {
				j.Phase = "ROLLING_BACK"
				if e = save(r.Config, *j); e != nil {
					return e
				}
				continue
			}
		}
		response, e := r.request(ctx, *j, stage)
		if e == nil {
			lastAck = r.Now()
			j.LastAck = lastAck
			if e = save(r.Config, *j); e != nil {
				return e
			}
			switch response.Action {
			case "COMPLETE":
				if e = installation.Confirm(ctx, r.Client, r.Config, j.Payload.Version); e != nil {
					return e
				}
				j.Phase = "DONE"
				return save(r.Config, *j)
			case "ROLLBACK", "CANCEL":
				j.Phase = "ROLLING_BACK"
				if e = save(r.Config, *j); e != nil {
					return e
				}
				continue
			}
		} else {
			r.report(e)
			var f *client.Failure
			if errors.As(e, &f) && f.Status == 409 || r.Now().Sub(lastAck) > agentupgrade.OfflineAfter {
				j.Phase = "ROLLING_BACK"
				if e = save(r.Config, *j); e != nil {
					return e
				}
				continue
			}
		}
		if e = r.wait(ctx); e != nil {
			return e
		}
	}
}
func (r *Runner) installWithLease(ctx context.Context, j *Journal) error {
	remaining := j.Deadline.Sub(r.Now())
	if remaining <= 0 {
		return fmt.Errorf("AGENT_UPGRADE_TIMEOUT")
	}
	work, cancel := context.WithTimeout(ctx, remaining)
	defer cancel()
	var mu sync.Mutex
	var pulseErr error
	done := make(chan struct{})
	stopped := make(chan struct{})
	copy := *j
	lastAck := j.LastAck
	go func() {
		defer close(stopped)
		last := lastAck
		for {
			timer := time.NewTimer(r.Interval)
			select {
			case <-done:
				timer.Stop()
				return
			case <-work.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			response, e := r.request(work, copy, "STARTED")
			if e == nil {
				last = r.Now()
				mu.Lock()
				lastAck = last
				mu.Unlock()
				if response.Action != "WAIT" {
					e = fmt.Errorf("AGENT_UPGRADE_STOP_REQUESTED")
				}
			}
			if e != nil {
				r.report(e)
				var f *client.Failure
				if errors.As(e, &f) && f.Status == 409 || r.Now().Sub(last) > agentupgrade.OfflineAfter || response != nil && response.Action != "WAIT" {
					mu.Lock()
					pulseErr = e
					mu.Unlock()
					cancel()
					return
				}
			}
		}
	}()
	e := r.install(work, j)
	close(done)
	<-stopped
	mu.Lock()
	defer mu.Unlock()
	j.LastAck = lastAck
	return errors.Join(e, pulseErr)
}
func (r *Runner) install(ctx context.Context, j *Journal) error {
	key, e := nodeartifacts.LoadPublicKey(r.Config.ReleasePublicKeyFile)
	if e != nil {
		return e
	}
	candidate := filepath.Join(jobDirectory(r.Config, *j), "candidate")
	if e = artifacts.DownloadUpgrade(ctx, r.Client, j.Payload, candidate, key); e != nil {
		return e
	}
	if e = os.Chmod(candidate, 0700); e != nil {
		return e
	}
	v, e := binaryVersion(ctx, candidate)
	if e != nil || v != j.Payload.Version {
		return fmt.Errorf("AGENT_UPGRADE_TARGET_VERSION_MISMATCH")
	}
	j.Phase = "SWITCHING"
	j.RestartedAt = r.Now()
	if e = save(r.Config, *j); e != nil {
		return e
	}
	if e = copyBinary(candidate, j.Binary, j.Payload.SHA256); e != nil {
		return e
	}
	if e = r.Runtime.Restart(ctx); e != nil {
		return e
	}
	return nil
}
func (r *Runner) rollback(ctx context.Context, j *Journal) error {
	if j.Phase != "ROLLED_BACK" {
		j.Phase = "ROLLING_BACK"
		j.RestartedAt = r.Now()
		if e := save(r.Config, *j); e != nil {
			return e
		}
		if e := copyBinary(filepath.Join(jobDirectory(r.Config, *j), "previous"), j.Binary, j.SourceSHA256); e != nil {
			return e
		}
		if e := r.Runtime.Restart(ctx); e != nil {
			return e
		}
		deadline := r.Now().Add(agentupgrade.HealthTimeout)
		for r.Runtime.Ready(r.Config, *j, j.Payload.Source) != nil {
			if !r.Now().Before(deadline) {
				return fmt.Errorf("AGENT_UPGRADE_ROLLBACK_HEALTH_FAILED")
			}
			if e := r.wait(ctx); e != nil {
				return e
			}
		}
		j.Phase = "ROLLED_BACK"
		if e := save(r.Config, *j); e != nil {
			return e
		}
	}
	for {
		_, e := r.request(ctx, *j, "FAILED")
		r.report(e)
		response, e := r.request(ctx, *j, "ROLLED_BACK")
		if e == nil && response.Action == "COMPLETE" {
			if e = installation.Confirm(ctx, r.Client, r.Config, j.Payload.Source); e != nil {
				return e
			}
			j.Phase = "DONE"
			return save(r.Config, *j)
		}
		r.report(e)
		if e = r.wait(ctx); e != nil {
			return e
		}
	}
}

// Recover loads only pre-existing identity material; it never registers or installs a new node.
func Recover(ctx context.Context, cfg config.Config, report func(error)) error {
	j, e := load(cfg)
	if e != nil || j == nil {
		return errors.Join(e, fmt.Errorf("AGENT_UPGRADE_JOURNAL_REQUIRED"))
	}
	credential, e := crypto.ReadPrivateFile(filepath.Join(cfg.Root, "conf", "credential"), 32)
	if e != nil || len(credential) != 32 {
		return fmt.Errorf("AGENT_UPGRADE_CREDENTIAL_INVALID")
	}
	defer clear(credential)
	http, e := client.NewHTTP(cfg)
	if e != nil {
		return e
	}
	defer http.CloseIdleConnections()
	c := &client.Client{HTTP: http, BaseURL: cfg.MasterURL, NodeID: j.NodeID, Credential: credential, Now: time.Now}
	return (&Runner{Config: cfg, Client: c, Report: report}).Run(ctx)
}
