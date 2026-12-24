package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"math"
	"strings"
)

func NodeError(reason string) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("NODE_NOT_FOUND", "资源不存在")
	case "AREA_IN_USE", "IP_IN_USE", "CONFLICT_REVISION", "RELEASE_CHANGED":
		return kerrors.Conflict("NODE_"+reason, "资源已变更或仍被引用，请刷新后重试")
	case "LINE_MEMBER":
		return kerrors.Conflict("NODE_"+reason, "节点还在线路里，请先从线路中移出，再改为二级节点")
	case "ARTIFACTS_UNAVAILABLE":
		return kerrors.ServiceUnavailable("NODE_"+reason, "可信节点制品不可用")
	default:
		return kerrors.BadRequest("NODE_"+reason, "节点参数无效")
	}
}
func ValidNodeID(id uint64) bool { return id > 0 && id <= math.MaxInt64 }
func ValidateArea(d *pb.Area) error {
	if d == nil || strings.TrimSpace(d.GetName()) == "" || len(d.GetName()) > 100 || d.GetL2ProbePort() < 1 || d.GetL2ProbePort() > 65535 {
		return NodeError("INVALID_AREA")
	}
	name := strings.TrimSpace(d.GetName())
	d.Name = &name
	return nil
}
func NodeUpdateFields(paths []string, allowed ...string) (map[string]bool, error) {
	fields, err := CustomerUpdateFields(paths, allowed...)
	if err != nil {
		return nil, NodeError("INVALID_MASK")
	}
	return fields, nil
}
