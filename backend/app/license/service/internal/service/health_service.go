package service

import (
	"context"

	licensev1 "cdn-go/api/gen/go/license/admin/service/v1"
	"cdn-go/pkg/apicontract"
	"google.golang.org/protobuf/types/known/emptypb"
)

// HealthService 无仓储依赖，仅报告进程健康。 / HealthService reports process health without repository dependencies.
type HealthService struct{}

func NewHealthService() *HealthService { return &HealthService{} }

// Health 不代表登录、订单或授权协议已经实现。 / Health does not assert availability of login, orders or licensing protocols.
func (*HealthService) Health(_ context.Context, request *emptypb.Empty) (*licensev1.HealthResponse, error) {
	if request == nil {
		return nil, apicontract.InvalidArgument("健康检查请求无效")
	}
	return &licensev1.HealthResponse{Status: "ok"}, nil
}
