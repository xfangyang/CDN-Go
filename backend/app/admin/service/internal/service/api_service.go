package service

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"

	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	"github.com/getkin/kin-openapi/openapi3"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/emptypb"

	"cdn-go/app/admin/service/cmd/server/assets"
	"cdn-go/app/admin/service/internal/data"

	adminV1 "cdn-go/api/gen/go/admin/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"

	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/routepolicy"
)

type ApiService struct {
	LicenseWriteGate
	adminV1.ApiServiceHTTPServer

	log *bLogger.Helper

	repo        *data.ApiRepo
	authorizer  *authorizer.Authorizer
	routePolicy *routepolicy.Registry
	afterSync   func(context.Context) error
}

func NewApiService(
	ctx *bootstrap.Context,
	repo *data.ApiRepo,
	authorizer *authorizer.Authorizer,
) *ApiService {
	svc := &ApiService{
		log:        ctx.NewLoggerHelper("api/service/admin-service"),
		repo:       repo,
		authorizer: authorizer,
	}

	return svc
}

// RegisterRoutePolicy 接收经传输路由校验后的登记表。 / Receive the registry only after validating transport inventory.
func (s *ApiService) RegisterRoutePolicy(registry *routepolicy.Registry) {
	s.routePolicy = registry
}

func (s *ApiService) init(ctx context.Context) error {
	if err := s.repo.AlignIdentitySequence(ctx); err != nil {
		return err
	}
	return s.syncWithOpenAPI(ctx)
}

func (s *ApiService) List(ctx context.Context, req *paginationV1.PagingRequest) (*permissionV1.ListApiResponse, error) {
	validated, err := prepareAdminList(req, "Api")
	if err != nil {
		return nil, err
	}
	req = validated

	return s.repo.List(ctx, req)
}

func (s *ApiService) Get(ctx context.Context, req *permissionV1.GetApiRequest) (*permissionV1.Api, error) {
	return s.repo.Get(ctx, req)
}

func (s *ApiService) Create(ctx context.Context, req *permissionV1.CreateApiRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}

	// 获取操作人信息
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}

	req.Data.CreatedBy = trans.Ptr(operator.UserId)

	if err = s.repo.Create(ctx, req); err != nil {
		return nil, err
	}

	// 重置权限策略
	if err = s.authorizer.ResetPolicies(ctx); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *ApiService) Update(ctx context.Context, req *permissionV1.UpdateApiRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}

	// 获取操作人信息
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}

	req.Data.Id = trans.Ptr(req.GetId())

	req.Data.UpdatedBy = trans.Ptr(operator.UserId)
	if req.UpdateMask != nil {
		req.UpdateMask.Paths = append(req.UpdateMask.Paths, "updated_by")
	}

	if err = s.repo.Update(ctx, req); err != nil {
		return nil, err
	}

	// 重置权限策略
	if err = s.authorizer.ResetPolicies(ctx); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *ApiService) Delete(ctx context.Context, req *permissionV1.DeleteApiRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := s.repo.Delete(ctx, req); err != nil {
		return nil, err
	}

	// 重置权限策略
	if err := s.authorizer.ResetPolicies(ctx); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *ApiService) SyncApis(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if _, err := auth.FromContext(ctx); err != nil {
		return nil, err
	}
	if err := s.init(ctx); err != nil {
		return nil, err
	}
	if s.afterSync != nil {
		if err := s.afterSync(ctx); err != nil {
			return nil, err
		}
	}
	if err := s.authorizer.ResetPolicies(ctx); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// syncWithOpenAPI 仅用文档补充实际登记路由的元信息。 / Use OpenAPI only as metadata for registered routes.
// M0-03: 保留的 proto 不得重新启用已移除 HTTP 服务。 / Retained proto definitions cannot re-enable removed HTTP services.
func (s *ApiService) syncWithOpenAPI(ctx context.Context) error {
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(assets.OpenApiData)
	if err != nil {
		s.log.Errorf(ctx, "load OpenAPI document failed: %v", err)
		return adminV1.ErrorInternalServerError("load OpenAPI document failed")
	}
	if doc == nil || doc.Paths == nil {
		return adminV1.ErrorInternalServerError("OpenAPI document paths is nil")
	}
	if s.routePolicy == nil {
		return adminV1.ErrorInternalServerError("validated route policy registry is missing")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return err
	}
	var apiList []*permissionV1.Api
	for _, route := range s.routePolicy.Routes() {
		resource := &permissionV1.Api{
			Path:      trans.Ptr(route.Path),
			Method:    trans.Ptr(route.Method),
			Operation: trans.Ptr(route.Operation),
			Status:    permissionV1.Api_ON.Enum(),
			CreatedBy: trans.Ptr(operator.UserId),
			UpdatedBy: trans.Ptr(operator.UserId),
		}
		if path := doc.Paths.Value(route.Path); path != nil {
			if operation := path.GetOperation(route.Method); operation != nil {
				resource.Operation = trans.Ptr(operation.OperationID)
				resource.Description = trans.Ptr(operation.Description)
				if len(operation.Tags) > 0 {
					module := operation.Tags[0]
					resource.Module = trans.Ptr(module)
					if tag := doc.Tags.Get(module); tag != nil {
						resource.ModuleDescription = trans.Ptr(tag.Description)
					}
					if businessModule, ok := constants.ServiceTagToBusinessModule[module]; ok && businessModule != identityV1.Module_MODULE_UNSPECIFIED {
						resource.BusinessModule = trans.Ptr(businessModule)
					}
				}
			}
		}
		apiList = append(apiList, resource)
	}
	return s.repo.SyncRegisteredAPIs(ctx, apiList)
}

// GetWalkRouteData 返回已校验的完整路由，包含独立 SSE。 / Expose validated inventory including separately served SSE routes.
func (s *ApiService) GetWalkRouteData(_ context.Context, _ *emptypb.Empty) (*permissionV1.ListApiResponse, error) {
	if s.routePolicy == nil {
		return nil, adminV1.ErrorInternalServerError("validated route policy registry is missing")
	}
	resp := &permissionV1.ListApiResponse{Items: []*permissionV1.Api{}}
	for index, route := range s.routePolicy.Routes() {
		resp.Items = append(resp.Items, &permissionV1.Api{
			Id: trans.Ptr(uint32(index + 1)), Path: trans.Ptr(route.Path),
			Method: trans.Ptr(route.Method), Operation: trans.Ptr(route.Operation),
			Status: permissionV1.Api_ON.Enum(),
		})
	}
	resp.Total = uint64(len(resp.Items))
	return resp, nil
}
