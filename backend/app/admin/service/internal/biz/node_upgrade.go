package biz

import (
	agent "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"context"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"time"
)

const NodeUpgradeTask = "NODE_UPGRADE"

type NodeUpgradeRepository interface {
	Create(context.Context, *pb.CreateNodeUpgradeRequest) (*pb.NodeUpgrade, error)
	Get(context.Context, uint64) (*pb.NodeUpgrade, error)
	List(context.Context, *paging.PagingRequest) (*pb.ListNodeUpgradesResponse, error)
	Report(context.Context, uint64, *agent.UpgradeStatusRequest) (*agent.UpgradeStatusResponse, error)
}

func UpgradeError(reason string) error {
	code := 409
	if reason == "INVALID_REQUEST" {
		code = 400
	}
	if reason == "NOT_FOUND" {
		code = 404
	}
	if reason == "NOT_READY" {
		code = 503
	}
	return kerrors.New(code, "NODE_UPGRADE_"+reason, "Agent upgrade rejected")
}

type UpgradeFailed struct{}

func (*UpgradeFailed) Error() string { return "NODE_UPGRADE_FAILED" }

// UpgradeOnline uses the same strict 60-second boundary as R-NODE-05.
func UpgradeOnline(heartbeat *time.Time, now time.Time) bool {
	return heartbeat != nil && !heartbeat.After(now) && now.Sub(*heartbeat) <= 60*time.Second
}
