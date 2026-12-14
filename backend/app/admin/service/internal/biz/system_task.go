package biz

import (
	"context"
	"time"
)

const TaskLease = time.Minute

// NodeTaskOutboxType is claimed only by the authenticated owning Agent. / 不由主控 worker 执行。
const NodeTaskOutboxType = "NODE_TASK"

var TaskTypes = []string{DNSRecordTaskType, "MAIL", "CDN_NOTIFICATION", "INTERNAL_FANOUT", "LEGACY_NOTIFICATION", ConfigBuildTask, TelemetryTask, NodeLifecycleTask, ESFirewallTask, NodeUpgradeTask, MonitorConvergeTask, MonitorNoticeTask, MonitorProjectionTask, PackageDNSJob, PackageSwitchJob, CertificateIssueTask}

type TaskOptions struct {
	Name, ResourceType, ResourceID string
	DependsOn                      []uint64
	Priority                       int32
	FailureAlert                   bool
}
type TaskJob struct {
	Recovery     bool
	ID, Revision uint64
	Kind         string
	Attempts     int32
}
type TaskRepository interface {
	ClaimTask(context.Context, time.Time, []string) (*TaskJob, error)
	CheckpointTask(context.Context, *TaskJob, time.Time) (bool, error)
	FinishTask(context.Context, *TaskJob, time.Time, error, string) error
}

// TaskCancellation is an explicit eligibility/stop decision, not an execution failure.
type TaskCancellation struct{ Reason string }

func (e *TaskCancellation) Error() string { return e.Reason }

// TaskExecutionError retains the underlying cause without logging remote replies or secrets.
type TaskExecutionError struct{ Cause error }

func (*TaskExecutionError) Error() string   { return "TASK_EXECUTION_FAILED: persistent retry scheduled" }
func (e *TaskExecutionError) Unwrap() error { return e.Cause }

// TaskDeferred is a known dependency wait, not a failed attempt.
type TaskDeferred struct {
	Reason string
	Delay  time.Duration
}

func (e *TaskDeferred) Error() string { return e.Reason }

func TaskSupportsDeferred(kind string) bool {
	switch kind {
	case NodeLifecycleTask, NodeUpgradeTask, DNSRecordTaskType, MonitorConvergeTask, PackageDNSJob, PackageSwitchJob:
		return true
	default:
		return false
	}
}
