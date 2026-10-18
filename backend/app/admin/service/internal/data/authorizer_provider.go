package data

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/api"
	"cdn-go/app/admin/service/internal/data/ent/permission"
	"cdn-go/app/admin/service/internal/data/ent/rolepermission"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/constants"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/routepolicy"
)

type authorizerRoleRepository interface {
	List(context.Context, *paginationV1.PagingRequest) (*permissionV1.ListRoleResponse, error)
	GetRolePermissionApiIDs(context.Context, uint32) ([]uint32, error)
}

type authorizerAPIRepository interface {
	GetApiByIDs(context.Context, []uint32) ([]*permissionV1.Api, error)
}

// AuthorizerProvider 权限数据提供者
type AuthorizerProvider struct {
	log *bLogger.Helper

	roleRepo authorizerRoleRepository
	apiRepo  authorizerAPIRepository
	registry *routepolicy.Registry
}

func NewAuthorizerProvider(
	ctx *bootstrap.Context,
	roleRepo *RoleRepo,
	apiRepo *ApiRepo,
	registry *routepolicy.Registry,
) authorizer.Provider {
	return &AuthorizerProvider{
		log:      ctx.NewLoggerHelper("authorizer-data-provider/data/admin-service"),
		roleRepo: activeAuthorizerRoles{RoleRepo: roleRepo, registry: registry},
		apiRepo:  apiRepo,
		registry: registry,
	}
}

// ProvideModels 提供模型数据
func (p *AuthorizerProvider) ProvideModels(engineName string) authorizer.ModelDataMap {
	if engineName == "casbin" {
		return make(authorizer.ModelDataMap)
	}
	return nil
}

// ProvidePolicies 提供策略数据
func (p *AuthorizerProvider) ProvidePolicies(ctx context.Context) (authorizer.PermissionDataMap, error) {
	if p.registry == nil {
		return nil, fmt.Errorf("authorization route registry is required")
	}
	// 系统视角读取保留调用方上下文。 / System reads preserve caller cancellation, deadlines and tracing.
	ctx = appViewer.NewSystemViewerContext(ctx)

	roles, err := p.roleRepo.List(ctx, &paginationV1.PagingRequest{NoPaging: trans.Ptr(true)})
	if err != nil {
		p.log.Errorf(ctx, "failed to list roles: %v", err)
		return nil, fmt.Errorf("list authorization roles: %w", err)
	}

	if roles == nil {
		return nil, fmt.Errorf("authorization roles response is missing")
	}

	result := make(authorizer.PermissionDataMap)
	var apiIDs []uint32
	var apis []*permissionV1.Api
	for _, role := range roles.Items {
		if role == nil || role.GetStatus() != permissionV1.Role_ON {
			continue
		}
		if role.GetCode() == "" {
			continue
		}
		if constants.IsTemplateRoleCode(role.GetCode()) || constants.IsReservedRoleCode(role.GetCode()) {
			continue
		}

		apiIDs, err = p.roleRepo.GetRolePermissionApiIDs(ctx, role.GetId())
		if err != nil {
			return nil, fmt.Errorf("get authorization APIs for role %d: %w", role.GetId(), err)
		}

		// 角色未绑定任何 API 时直接跳过：GetApiByIDs 对空集合返回 400，
		// 逐角色刷 ERROR 日志纯属误导。
		if len(apiIDs) == 0 {
			continue
		}

		apis, err = p.apiRepo.GetApiByIDs(ctx, apiIDs)
		if err != nil {
			return nil, fmt.Errorf("load authorization APIs for role %d: %w", role.GetId(), err)
		}

		var authorizerDataArray authorizer.PermissionDataArray
		for _, api := range apis {
			if api == nil || api.GetStatus() != permissionV1.Api_ON {
				continue
			}
			route, declared := p.registry.Lookup(api.GetMethod(), api.GetPath())
			if !declared || route.Public {
				continue
			}

			var data = authorizer.PermissionData{
				Domain: strconv.FormatUint(uint64(role.GetTenantId()), 10),
				Path:   api.GetPath(),
				Method: api.GetMethod(),
			}
			authorizerDataArray = append(authorizerDataArray, data)
		}
		if len(authorizerDataArray) > 0 {
			result[role.GetCode()] = authorizerDataArray
		}
	}

	return result, nil
}

// activeAuthorizerRoles 只收紧授权查询。 / activeAuthorizerRoles narrows authorization reads without changing management lists.
// 现有角色编辑器按权限 ID 创建 ON/ALLOW 关联。 / The role editor creates ON/ALLOW links from permission IDs.
// DENY 不生成允许策略，不改变多角色裁决。 / DENY links never grant access or add cross-role deny precedence.
type activeAuthorizerRoles struct {
	*RoleRepo
	registry *routepolicy.Registry
}

func (r activeAuthorizerRoles) GetRolePermissionApiIDs(ctx context.Context, roleID uint32) ([]uint32, error) {
	assigned, err := r.entClient.Client().RolePermission.Query().Where(
		rolepermission.RoleIDEQ(roleID),
		rolepermission.StatusEQ(rolepermission.StatusOn),
		rolepermission.EffectEQ(rolepermission.EffectAllow),
	).Select(rolepermission.FieldPermissionID).Ints(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active role permissions: %w", err)
	}
	if len(assigned) == 0 {
		return nil, nil
	}
	ids := make([]uint32, len(assigned))
	for i, id := range assigned {
		ids[i] = uint32(id)
	}

	codes, err := r.entClient.Client().Permission.Query().Where(
		permission.IDIn(ids...), permission.StatusEQ(permission.StatusOn),
	).Select(permission.FieldCode).Strings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list enabled permission codes: %w", err)
	}
	if r.registry == nil {
		return nil, fmt.Errorf("authorization route registry is required")
	}
	current, err := r.entClient.Client().Role.Get(ctx, roleID)
	if err != nil {
		return nil, err
	}
	codes = slices.DeleteFunc(codes, func(code string) bool {
		return current.Code == nil || !biz.PermissionAllowedForRole(*current.Code, code)
	})
	apis, err := r.entClient.Client().Api.Query().Where(api.StatusEQ(api.StatusOn)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list enabled APIs: %w", err)
	}
	var result []uint32
	for _, item := range apis {
		if item.Method == nil || item.Path == nil {
			continue
		}
		route, ok := r.registry.Lookup(*item.Method, *item.Path)
		if !ok {
			continue
		}
		for _, code := range route.PermissionCodes() {
			if slices.Contains(codes, code) {
				result = append(result, item.ID)
				break
			}
		}
	}
	return result, nil
}
