package biz

import (
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestM205TaskPolicy_R_TASK_01(t *testing.T) {
	for _, s := range []string{"SUCCEEDED", "FAILED", "CANCELLED"} {
		require.True(t, TaskTerminal(s))
	}
	for _, s := range []string{"PENDING", "RUNNING", "RETRY", ""} {
		require.False(t, TaskTerminal(s))
	}
	first := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
	require.False(t, TaskDeadlineReached(first.Add(100*time.Hour), nil))
	require.False(t, TaskDeadlineReached(first.Add(24*time.Hour-time.Nanosecond), &first))
	require.True(t, TaskDeadlineReached(first.Add(24*time.Hour), &first))
	for i, d := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, 30 * time.Minute} {
		require.Equal(t, d, MailRetryDelay(int32(i+1)))
	}
	for _, tt := range []struct {
		states []string
		ready  bool
		reason string
	}{
		{nil, true, ""}, {[]string{"SUCCEEDED", "SUCCEEDED"}, true, ""}, {[]string{"PENDING", "RETRY", "RUNNING"}, false, ""},
		{[]string{"PENDING", "FAILED"}, false, "TASK_DEPENDENCY_UNSUCCESSFUL"}, {[]string{"CANCELLED"}, false, "TASK_DEPENDENCY_UNSUCCESSFUL"},
	} {
		ready, reason := TaskDependencies(tt.states)
		require.Equal(t, tt.ready, ready)
		require.Equal(t, tt.reason, reason)
	}
}
func TestM205DependencyGraphAndStableLogReasons(t *testing.T) {
	require.NoError(t, ValidateTaskGraph(3, []uint64{2}, map[uint64][]uint64{1: nil, 2: {1}}))
	for _, tt := range []struct {
		id    uint64
		deps  []uint64
		graph map[uint64][]uint64
	}{
		{1, []uint64{1}, map[uint64][]uint64{}}, {3, []uint64{1}, map[uint64][]uint64{1: {2}, 2: {1}}},
		{1, []uint64{2}, map[uint64][]uint64{}}, {0, nil, map[uint64][]uint64{}}, {3, []uint64{1, 1}, map[uint64][]uint64{1: nil}},
	} {
		require.Error(t, ValidateTaskGraph(tt.id, tt.deps, tt.graph))
	}
	for _, code := range []string{"", "INVALID_PASSWORD", "AUTHENTICATION_INCOMPLETE"} {
		require.Equal(t, code, SafeLogReason(code))
	}
	for _, bad := range []string{"test-only-secret", "error: test-only-password", string(make([]byte, 81))} {
		require.Equal(t, "OPERATION_FAILED", SafeLogReason(bad))
	}
	require.Equal(t, "TASK_CANCELLED", (&TaskCancellation{Reason: "TASK_CANCELLED"}).Error())
	e := &TaskExecutionError{Cause: context.Canceled}
	require.ErrorIs(t, e, context.Canceled)
	require.NotContains(t, e.Error(), "test-only-secret")
	require.False(t, errors.Is(e, context.DeadlineExceeded))
}
