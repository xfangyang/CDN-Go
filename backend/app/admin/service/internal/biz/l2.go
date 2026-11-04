package biz

import (
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/l2policy"
	kerrors "github.com/go-kratos/kratos/v2/errors"
)

func L2Error(reason string) error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("L2_"+reason, "L2 资源不存在")
	case "CONFLICT_REVISION", "IN_USE", "NODE_IN_USE", "BUILTIN_READ_ONLY", "REFERENCE_UNAVAILABLE":
		return kerrors.Conflict("L2_"+reason, "L2 资源已变更、为内置只读资源或仍被引用，请刷新并先解除引用")
	default:
		return kerrors.BadRequest("L2_"+reason, "L2 参数无效")
	}
}

// ValidateL2Config keeps policy choices explicit; no implicit mode or algorithm. / M4-06。
func ValidateL2Config(d *pb.L2Config) error {
	if d == nil || strings.TrimSpace(d.GetName()) == "" || len(d.GetName()) > 128 || !ValidNodeID(d.GetAreaId()) {
		return L2Error("INVALID_CONFIG")
	}
	if d.GetMode() != pb.L2Mode_L2_MODE_CACHE_ONLY && d.GetMode() != pb.L2Mode_L2_MODE_GLOBAL {
		return L2Error("INVALID_MODE")
	}
	if d.GetLoadMethod() != pb.L2LoadMethod_L2_LOAD_METHOD_ROUND_ROBIN && d.GetLoadMethod() != pb.L2LoadMethod_L2_LOAD_METHOD_URL_HASH {
		return L2Error("INVALID_LOAD_METHOD")
	}
	name := strings.TrimSpace(d.GetName())
	d.Name = &name
	return nil
}

func ValidateL2Condition(d *pb.L2Condition) error {
	if d == nil || strings.TrimSpace(d.GetName()) == "" || len(d.GetName()) > 128 {
		return L2Error("INVALID_CONDITION")
	}
	canonical, e := l2policy.CanonicalExpression([]byte(d.GetExpressionJson()))
	if e != nil {
		return L2Error("INVALID_EXPRESSION")
	}
	name := strings.TrimSpace(d.GetName())
	d.Name, d.ExpressionJson = &name, &canonical
	return nil
}

// NormalizeL2Members validates all configured rows, independently of current health. / U-065。
func NormalizeL2Members(inputs []*pb.L2MemberInput) ([]*pb.L2MemberInput, error) {
	result := make([]*pb.L2MemberInput, 0, len(inputs))
	seen := map[[2]uint64]bool{}
	weights := map[uint64]uint32{}
	for _, in := range inputs {
		if in == nil || !ValidNodeID(in.GetNodeId()) || in.GetConditionId() != 0 && !ValidNodeID(in.GetConditionId()) {
			return nil, L2Error("INVALID_MEMBER")
		}
		weight := uint32(1)
		if in.Weight != nil {
			weight = in.GetWeight()
		}
		if weight < 1 || weight > 100 {
			return nil, L2Error("INVALID_WEIGHT")
		}
		key := [2]uint64{in.NodeId, in.ConditionId}
		if seen[key] {
			return nil, L2Error("DUPLICATE_MEMBER")
		}
		if previous, ok := weights[in.NodeId]; ok && previous != weight {
			return nil, L2Error("WEIGHT_CONFLICT")
		}
		seen[key], weights[in.NodeId] = true, weight
		result = append(result, &pb.L2MemberInput{NodeId: in.NodeId, ConditionId: in.ConditionId, Weight: &weight})
	}
	return result, nil
}
