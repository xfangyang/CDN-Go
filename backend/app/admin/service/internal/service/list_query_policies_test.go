package service

import (
	onlineSessionV1 "cdn-go/api/gen/go/online_session/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/structpb"
	"strings"
	"testing"
)

func listCall[T any](call func(context.Context, *paginationV1.PagingRequest) (*T, error)) func(*paginationV1.PagingRequest) error {
	return func(req *paginationV1.PagingRequest) error { _, err := call(context.Background(), req); return err }
}

// M0-04 / §6.2：每个启用列表必须在访问空仓储前拒绝非法参数。 / Every enabled list rejects invalid arguments before repository access.
func TestAdminListEntryGuards(t *testing.T) {
	entries := map[string]func(*paginationV1.PagingRequest) error{
		"AccessKeyService/List":                              listCall((&AccessKeyService{}).List),
		"ApiService/List":                                    listCall((&ApiService{}).List),
		"ApiAuditLogService/List":                            listCall((&ApiAuditLogService{}).List),
		"ConfigService/List":                                 listCall((&ConfigService{}).List),
		"DataAccessAuditLogService/List":                     listCall((&DataAccessAuditLogService{}).List),
		"DictEntryService/List":                              listCall((&DictEntryService{}).List),
		"DictTypeService/List":                               listCall((&DictTypeService{}).List),
		"FileService/List":                                   listCall((&FileService{}).List),
		"InternalMessageCategoryService/List":                listCall((&InternalMessageCategoryService{}).List),
		"InternalMessageService/ListMessage":                 listCall((&InternalMessageService{}).ListMessage),
		"InternalMessageRecipientService/ListUserInbox":      listCall((&InternalMessageRecipientService{}).ListUserInbox),
		"LanguageService/List":                               listCall((&LanguageService{}).List),
		"LoginAuditLogService/List":                          listCall((&LoginAuditLogService{}).List),
		"LoginPolicyService/List":                            listCall((&LoginPolicyService{}).List),
		"MenuService/List":                                   listCall((&MenuService{}).List),
		"NotificationChannelService/ListNotificationChannel": listCall((&NotificationChannelService{}).ListNotificationChannel),
		"NotificationService/ListNotificationDelivery":       listCall((&NotificationService{}).ListNotificationDelivery),
		"NotificationRuleService/ListNotificationRule":       listCall((&NotificationRuleService{}).ListNotificationRule),
		"OperationAuditLogService/List":                      listCall((&OperationAuditLogService{}).List),
		"OrgUnitService/List":                                listCall((&OrgUnitService{}).List),
		"PermissionAuditLogService/List":                     listCall((&PermissionAuditLogService{}).List),
		"PermissionGroupService/List":                        listCall((&PermissionGroupService{}).List),
		"PermissionService/List":                             listCall((&PermissionService{}).List),
		"PolicyEvaluationLogService/List":                    listCall((&PolicyEvaluationLogService{}).List),
		"PositionService/List":                               listCall((&PositionService{}).List),
		"RoleService/List":                                   listCall((&RoleService{}).List),
		"UserService/List":                                   listCall((&UserService{}).List),
	}
	requests := []*paginationV1.PagingRequest{
		{FilteringType: &paginationV1.PagingRequest_Query{Query: `{"unknown":"value"}`}},
		{FilteringType: &paginationV1.PagingRequest_Query{Query: `{"id":`}},
		{PageSize: trans.Ptr(uint32(101))},
		{OrderBy: trans.Ptr(`["unknown"]`)},
		{FieldMask: &fieldmaskpb.FieldMask{Paths: []string{"unknown"}}},
	}
	for name, call := range entries {
		t.Run(name, func(t *testing.T) {
			for _, req := range requests {
				err := call(req)
				require.Error(t, err)
				require.Equal(t, int32(400), errors.FromError(err).Code)
				require.Equal(t, "BAD_REQUEST", errors.Reason(err))
			}
		})
	}
	// 描述符中的闲置租户服务未注册 HTTP，其他通用列表必须全部受测。 / Dormant tenant services have no HTTP registration; all remaining generic lists must be covered.
	dormant := map[string]bool{"TenantService": true, "PlanService": true, "PlanQuotaService": true, "PlanModuleService": true}
	count := 0
	protoregistry.GlobalFiles.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		if file.Package() != "admin.service.v1" {
			return true
		}
		for i := 0; i < file.Services().Len(); i++ {
			svc := file.Services().Get(i)
			if dormant[string(svc.Name())] {
				continue
			}
			for j := 0; j < svc.Methods().Len(); j++ {
				method := svc.Methods().Get(j)
				if method.Input().FullName() != "pagination.PagingRequest" {
					continue
				}
				name := strings.Join([]string{string(svc.Name()), string(method.Name())}, "/")
				require.Contains(t, entries, name)
				count++
			}
		}
		return true
	})
	require.Len(t, entries, count)
	_, err := (&OnlineSessionService{}).ListOnlineSession(context.Background(), &onlineSessionV1.ListOnlineSessionRequest{PageSize: trans.Ptr(uint32(101))})
	require.Error(t, err)
	require.Equal(t, int32(400), errors.FromError(err).Code)
}

// M0-04 / §6.2：保留菜单名称搜索，仅允许声明的 meta.title。 / Preserve menu title search with only the declared meta.title path.
func TestMenuListDeclaredJSONTitle(t *testing.T) {
	client := enttest.NewEntClientForTest(t)
	svc := newMenuServiceForTest(t, client)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	for _, title := range []string{"CDN overview", "other page"} {
		_, err := client.Client().Menu.Create().SetName(title).SetMeta(&permissionV1.MenuMeta{Title: trans.Ptr(title)}).Save(ctx)
		require.NoError(t, err)
	}
	response, err := svc.List(ctx, &paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_Query{Query: `{"meta.title__contains":"CDN"}`}})
	require.NoError(t, err)
	require.Equal(t, uint64(1), response.Total)
	require.Len(t, response.Items, 1)
	require.Equal(t, "CDN overview", response.Items[0].GetMeta().GetTitle())
	for _, query := range []string{`{"meta.unknown__contains":"x"}`, `{"meta.title.child__contains":"x"}`, `{"meta.title' OR 1=1__contains":"x"}`} {
		response, err = svc.List(ctx, &paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_Query{Query: query}})
		require.Error(t, err)
		require.Nil(t, response)
		require.Equal(t, int32(400), errors.FromError(err).Code)
	}
}

// M0-04：AIP 和结构化 JSON 字段使用相同明确白名单。 / AIP and structured JSON filters share the same explicit allowlist.
func TestMenuListDeclaredJSONInputForms(t *testing.T) {
	client := enttest.NewEntClientForTest(t)
	svc := newMenuServiceForTest(t, client)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	for _, title := range []string{"CDN overview", "other page"} {
		_, err := client.Client().Menu.Create().SetName(title).SetMeta(&permissionV1.MenuMeta{Title: trans.Ptr(title)}).Save(ctx)
		require.NoError(t, err)
	}
	for _, req := range []*paginationV1.PagingRequest{
		{FilteringType: &paginationV1.PagingRequest_Filter{Filter: `contains(meta.title, "CDN")`}},
		{FilteringType: &paginationV1.PagingRequest_FilterExpr{FilterExpr: &paginationV1.FilterExpr{Type: paginationV1.ExprType_AND, Conditions: []*paginationV1.FilterCondition{{Field: "meta", JsonPath: trans.Ptr("title"), Op: paginationV1.Operator_CONTAINS, ValueOneof: &paginationV1.FilterCondition_JsonValue{JsonValue: structpb.NewStringValue("CDN")}}}}}},
	} {
		response, err := svc.List(ctx, req)
		require.NoError(t, err)
		require.Equal(t, uint64(1), response.Total)
		require.Len(t, response.Items, 1)
		require.Equal(t, "CDN overview", response.Items[0].GetMeta().GetTitle())
	}
}
