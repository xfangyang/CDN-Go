package biz

import (
	"context"
	"fmt"
	"regexp"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"
	kerrors "github.com/go-kratos/kratos/v2/errors"
)

const ConfigBuildTask = "CONFIG_BUILD"

func ConfigError(reason string) error {
	code := 400
	switch reason {
	case "NOT_FOUND":
		code = 404
	case "NOT_READY", "CAPABILITY_UNSUPPORTED", "RESULT_CONFLICT":
		code = 409
	case "SIGNING_UNCONFIGURED":
		code = 503
	}
	return kerrors.New(code, "CONFIG_"+reason, "Configuration publication rejected")
}

type ConfigBuildInput struct {
	NodeID     uint64 `json:"node_id"`
	Generation uint64 `json:"generation"`
}
type ConfigDownload struct {
	Metadata configbundle.Metadata
	Content  []byte
}
type ConfigRepository interface {
	DesiredVersion(context.Context, uint64) (uint64, error)
	Download(context.Context, uint64, uint64) (*ConfigDownload, error)
	Result(context.Context, uint64, *agentpb.ConfigResultRequest) error
	GetPublication(context.Context, uint64) (*pb.ConfigPublication, error)
	RetryPublication(context.Context, uint64) error
	Merge(context.Context) error
	Build(context.Context, *TaskJob, ConfigBuildInput) (uint64, error)
}

// ConfigBuild re-notifies even after an already-committed build is redelivered. / U-032 通知故障可续做。
type ConfigBuild struct {
	Repository ConfigRepository
	Wakeup     AgentWakeup
}

func (u ConfigBuild) Execute(ctx context.Context, job *TaskJob, in ConfigBuildInput) error {
	id, err := u.Repository.Build(ctx, job, in)
	if err != nil {
		return err
	}
	if id != 0 && u.Wakeup != nil {
		return u.Wakeup.Notify(ctx, id)
	}
	return nil
}
func ConfigBlobAAD(sha string) string    { return "master:config-blob:" + sha }
func ConfigKeysAAD(nodeID uint64) string { return fmt.Sprintf("master:config-keys:%d", nodeID) }
func ConfigResultAAD(nodeID, version uint64) string {
	return fmt.Sprintf("master:config-result:%d:%d", nodeID, version)
}

var configErrorCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

func ValidateConfigResult(r *agentpb.ConfigResultRequest) error {
	if r == nil || r.Version == 0 || r.Version > 1<<63-1 || r.RollbackVersion > 1<<63-1 || len(r.ErrorSummary) > 4096 {
		return AgentError("INVALID_REQUEST")
	}
	switch r.Status {
	case "APPLIED":
		if r.RollbackVersion != 0 || r.ErrorCode != "" || r.ErrorSummary != "" {
			return AgentError("INVALID_REQUEST")
		}
	case "FAILED":
		if !configErrorCode.MatchString(r.ErrorCode) || r.RollbackVersion == r.Version {
			return AgentError("INVALID_REQUEST")
		}
	default:
		return AgentError("INVALID_REQUEST")
	}
	return nil
}
