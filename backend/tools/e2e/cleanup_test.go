package main

import (
	"errors"
	"github.com/stretchr/testify/require"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// M1-05: graceful exits never trigger a stale-group SIGKILL; actual stop failures remain gate failures.
func TestM105ManagedCleanupSignalsOnlyLiveChildren(t *testing.T) {
	for _, mode := range []string{"already-exited", "graceful", "timeout", "error"} {
		t.Run(mode, func(t *testing.T) {
			p := &child{name: "test-only", cmd: &exec.Cmd{Process: &os.Process{Pid: 42}}, exited: make(chan struct{})}
			var signals []syscall.Signal
			failure := errors.New("test-only-signal-failure")
			if mode == "already-exited" {
				close(p.exited)
			}
			err := stopChild(p, time.Millisecond, func(pid int, sig syscall.Signal) error {
				require.Equal(t, -42, pid)
				signals = append(signals, sig)
				if mode == "error" {
					return failure
				}
				if mode == "graceful" || sig == syscall.SIGKILL {
					close(p.exited)
				}
				return nil
			})
			if mode == "error" {
				require.ErrorIs(t, err, failure)
				return
			}
			require.NoError(t, err)
			switch mode {
			case "already-exited":
				require.Empty(t, signals)
			case "graceful":
				require.Equal(t, []syscall.Signal{syscall.SIGTERM}, signals)
			case "timeout":
				require.Equal(t, []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL}, signals)
			}
		})
	}
}
