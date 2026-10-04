package service

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/middleware/auth"
	"context"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"testing"
)

type unavailablePolicyProvider struct{}

func (unavailablePolicyProvider) ProvideModels(string) authorizer.ModelDataMap { return nil }
func (unavailablePolicyProvider) ProvidePolicies(context.Context) (authorizer.PermissionDataMap, error) {
	return nil, authorizer.ErrUnavailable
}

// M0-R1 / R-AUTH-06：角色、权限、接口写入不能吞掉策略重载失败。 / All management mutations propagate reload failure.
func TestM0R1ManagementReturnsReloadFailures(t *testing.T) {
	e := newBootstrapTestEnv(t)
	ctx := auth.NewContext(e.ctx, &authenticationV1.UserTokenPayload{UserId: 1})
	bctx := bootstrap.NewContextWithParam(context.Background(), nil, &conf.Bootstrap{Authz: &conf.Authorization{Type: "casbin"}}, bLogger.NopLogger())
	engine, err := authorizer.NewAuthorizer(bctx, unavailablePolicyProvider{})
	require.NoError(t, err)
	t.Cleanup(engine.Close)
	e.role.authorizer, e.permission.authorizer, e.api.authorizer = engine, engine, engine
	for _, tc := range []struct {
		name   string
		create func() (*emptypb.Empty, error)
		update func(uint32) (*emptypb.Empty, error)
		remove func(uint32) (*emptypb.Empty, error)
		id     func() uint32
	}{
		{"role", func() (*emptypb.Empty, error) {
			return e.role.Create(ctx, &permissionV1.CreateRoleRequest{Data: &permissionV1.Role{Code: trans.Ptr("test:reload"), Name: trans.Ptr("test-only role")}})
		},
			func(id uint32) (*emptypb.Empty, error) {
				return e.role.Update(ctx, &permissionV1.UpdateRoleRequest{Id: id, Data: &permissionV1.Role{Name: trans.Ptr("updated")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}})
			},
			func(id uint32) (*emptypb.Empty, error) {
				return e.role.Delete(ctx, &permissionV1.DeleteRoleRequest{QueryBy: &permissionV1.DeleteRoleRequest_Id{Id: id}})
			}, func() uint32 { return e.client.Role.Query().OnlyX(e.ctx).ID }},
		{"permission", func() (*emptypb.Empty, error) {
			return e.permission.Create(ctx, &permissionV1.CreatePermissionRequest{Data: &permissionV1.Permission{Code: trans.Ptr("test:reload"), Name: trans.Ptr("test-only permission")}})
		},
			func(id uint32) (*emptypb.Empty, error) {
				return e.permission.Update(ctx, &permissionV1.UpdatePermissionRequest{Id: id, Data: &permissionV1.Permission{Name: trans.Ptr("updated")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}})
			},
			func(id uint32) (*emptypb.Empty, error) {
				return e.permission.Delete(ctx, &permissionV1.DeletePermissionRequest{QueryBy: &permissionV1.DeletePermissionRequest_Id{Id: id}})
			}, func() uint32 { return e.client.Permission.Query().OnlyX(e.ctx).ID }},
		{"api", func() (*emptypb.Empty, error) {
			return e.api.Create(ctx, &permissionV1.CreateApiRequest{Data: &permissionV1.Api{Path: trans.Ptr("/test/reload"), Method: trans.Ptr("GET")}})
		},
			func(id uint32) (*emptypb.Empty, error) {
				return e.api.Update(ctx, &permissionV1.UpdateApiRequest{Id: id, Data: &permissionV1.Api{Description: trans.Ptr("updated")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"description"}}})
			},
			func(id uint32) (*emptypb.Empty, error) {
				return e.api.Delete(ctx, &permissionV1.DeleteApiRequest{QueryBy: &permissionV1.DeleteApiRequest_Id{Id: id}})
			}, func() uint32 { return e.client.Api.Query().OnlyX(e.ctx).ID }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response, err := tc.create()
			require.ErrorIs(t, err, authorizer.ErrUnavailable)
			require.Nil(t, response)
			id := tc.id()
			response, err = tc.update(id)
			require.ErrorIs(t, err, authorizer.ErrUnavailable)
			require.Nil(t, response)
			response, err = tc.remove(id)
			require.ErrorIs(t, err, authorizer.ErrUnavailable)
			require.Nil(t, response)
		})
	}
}

// M0-R1：保留角色码和接口挂载均拒绝从管理接口写入。 / Reject reserved role codes and mutable API bindings.
func TestM0R1ReservedRoleAndReadOnlyBindings(t *testing.T) {
	e := newBootstrapTestEnv(t)
	ctx := auth.NewContext(e.ctx, &authenticationV1.UserTokenPayload{UserId: 1})
	_, err := e.role.Create(ctx, &permissionV1.CreateRoleRequest{Data: &permissionV1.Role{Code: trans.Ptr(constants.MachineRoleCode), Name: trans.Ptr("test-only reserved")}})
	require.ErrorContains(t, err, "reserved role code")
	require.Zero(t, e.client.Role.Query().CountX(e.ctx))
	_, err = e.role.Create(ctx, &permissionV1.CreateRoleRequest{Data: &permissionV1.Role{Code: trans.Ptr("test:normal"), Name: trans.Ptr("normal")}})
	require.NoError(t, err)
	id := e.client.Role.Query().OnlyX(e.ctx).ID
	_, err = e.role.Update(ctx, &permissionV1.UpdateRoleRequest{Id: id, Data: &permissionV1.Role{Code: trans.Ptr(constants.MachineRoleCode)}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"code"}}})
	require.ErrorContains(t, err, "reserved role code")
	_, err = e.permission.Create(ctx, &permissionV1.CreatePermissionRequest{Data: &permissionV1.Permission{Code: trans.Ptr("test:manual"), ApiIds: []uint32{42}}})
	require.Error(t, err)
	_, err = e.permission.Update(ctx, &permissionV1.UpdatePermissionRequest{Id: 42, Data: &permissionV1.Permission{}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"api_ids"}}})
	require.Error(t, err)
	require.Zero(t, e.client.Permission.Query().CountX(e.ctx))
}
