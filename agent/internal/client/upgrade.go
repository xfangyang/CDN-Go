package client

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"context"
	"strconv"
)

func (c *Client) UpgradeStatus(ctx context.Context, q *pb.UpgradeStatusRequest) (*pb.UpgradeStatusResponse, error) {
	r := new(pb.UpgradeStatusResponse)
	e := c.JSON(ctx, "POST", "/agent/v1/upgrades/"+strconv.FormatUint(q.TargetId, 10)+"/status", "", q, r, "")
	return r, e
}
