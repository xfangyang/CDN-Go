package agentproto

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"math"
	"slices"
)

var TaskTypes = []string{"PURGE_URL", "PURGE_DIR", "PRELOAD_URL", "UNBLOCK_IP", "UNBLOCK_SITE", "IPSET_SYNC", "UPGRADE_AGENT", "UPGRADE_EDGE", "SET_MASTER_ADDRESS", "RESET_FILEBEAT", "COLLECT_DIAGNOSTICS", "FORCE_RESYNC", "ACME_HTTP_TOKEN"}

// Stable result codes contain no command output or secrets. / 未交付执行器明确失败。
var ResultCodes = []string{"UNSUPPORTED_TASK", "TASK_EXECUTION_FAILED", "TASK_CANCELLED", "LICENSE_READ_ONLY"}

func ValidateResult(r *pb.TaskResultRequest) error {
	if r == nil || r.Id == 0 || r.Id > math.MaxInt64 || r.LeaseRevision == 0 || r.LeaseRevision > math.MaxInt64 || len(r.Result) > MaxBodyBytes/2 {
		return ErrInvalid
	}
	if r.Success && r.ErrorCode != "" || !r.Success && !slices.Contains(ResultCodes, r.ErrorCode) {
		return ErrInvalid
	}
	return nil
}
