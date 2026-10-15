package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

// AdminRepository exposes only explicit business operations; there is no generic license update/delete.
// 仓储只暴露明确动作，禁止通用授权更新或删除。
type AdminRepository interface {
	ListCustomer(context.Context, *paging.PagingRequest) (*pb.ListCustomerResponse, error)
	ListTemplate(context.Context, *paging.PagingRequest) (*pb.ListTemplateResponse, error)
	ListLicense(context.Context, *paging.PagingRequest) (*pb.ListLicenseResponse, error)
	ListCheckEvent(context.Context, *paging.PagingRequest) (*pb.ListCheckEventResponse, error)
	ListChangeLog(context.Context, *paging.PagingRequest) (*pb.ListChangeLogResponse, error)
	ListPermission(context.Context, *paging.PagingRequest) (*pb.ListPermissionResponse, error)
	ListRole(context.Context, *paging.PagingRequest) (*pb.ListRoleResponse, error)
	ListMenu(context.Context, *paging.PagingRequest) (*pb.ListMenuResponse, error)
	GetCustomer(context.Context, uint64) (*pb.Customer, error)
	GetTemplate(context.Context, uint64) (*pb.Template, error)
	GetLicense(context.Context, uint64) (*pb.License, error)
	CreateCustomer(context.Context, uint64, *pb.Customer) (*pb.Customer, error)
	UpdateCustomer(context.Context, uint64, *pb.UpdateCustomerRequest) (*pb.Customer, error)
	CreateTemplate(context.Context, uint64, *pb.Template) (*pb.Template, error)
	UpdateTemplate(context.Context, uint64, *pb.UpdateTemplateRequest) (*pb.Template, error)
	Overview(context.Context) (*pb.OverviewResponse, error)
	SaveRole(context.Context, uint64, uint64, uint64, *pb.Role) (*pb.Role, error)
	RolePermissions(context.Context, []*pb.Role) error
	ListAccounts(context.Context, *paging.PagingRequest) (*pb.ListSellerAccountResponse, error)
	SaveAccount(context.Context, uint64, uint64, uint64, *pb.SellerAccount, string) (*pb.SellerAccount, error)
	SyncMenus(context.Context) error
}
