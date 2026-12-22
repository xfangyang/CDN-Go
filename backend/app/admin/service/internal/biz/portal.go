package biz

import (
	"context"
	"slices"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	permission "cdn-go/api/gen/go/permission/service/v1"
)

// PortalMenuPermission runs after GoWind composes parent paths; component/name identify the reviewed page. / 不以拼接后的路径误认保留接口。
func PortalMenuPermission(m *permission.Menu) string {
	if m.GetName() == "Analytics" && m.GetComponent() == "dashboard/cdn/index.vue" {
		return "cdn:overview:view"
	}
	return ""
}

// PortalAccess carries effective permission points, never role-name shortcuts. / M2-07 各分区单独校验权限。
type PortalAccess struct {
	Account *pb.MasterAccount
	Codes   []string
}

func (a PortalAccess) Allows(code string) bool { return slices.Contains(a.Codes, code) }

type PortalRepository interface {
	AdminOverview(context.Context, PortalAccess) (*pb.AdminPortalOverview, error)
	UserOverview(context.Context, PortalAccess) (*pb.UserPortalOverview, error)
}
type PortalUsecase struct{ Repository PortalRepository }

func (u PortalUsecase) Admin(ctx context.Context, a PortalAccess) (*pb.AdminPortalOverview, error) {
	if err := checkPortalAccess(a, "ADMIN", "cdn:overview:view"); err != nil {
		return nil, err
	}
	return u.Repository.AdminOverview(ctx, a)
}
func (u PortalUsecase) User(ctx context.Context, a PortalAccess) (*pb.UserPortalOverview, error) {
	if err := checkPortalAccess(a, "CUSTOMER", "cdn:portal:view"); err != nil {
		return nil, err
	}
	return u.Repository.UserOverview(ctx, a)
}
func checkPortalAccess(a PortalAccess, kind, code string) error {
	if a.Account.GetId() == 0 || a.Account.GetUserType() != kind || !a.Allows(code) {
		return CustomerError("FORBIDDEN")
	}
	return nil
}

// UserNavigation is an explicit portal catalog, not arbitrary database routes. / R-AUTH-01/08 禁止下发管理路由或未实现页面。
func UserNavigation(a PortalAccess) (*pb.UserPortalNavigation, error) {
	if err := checkPortalAccess(a, "CUSTOMER", "cdn:portal:view"); err != nil {
		return nil, err
	}
	catalog := []*pb.PortalMenuItem{
		{Key: "overview", Path: "/", Permission: "cdn:portal:view"},
		{Key: "statistics-realtime", Path: "/statistics/realtime", Permission: "cdn:my-statistics:view"},
		{Key: "statistics-ranking", Path: "/statistics/ranking", Permission: "cdn:my-statistics:view"},
		{Key: "statistics-ports", Path: "/statistics/ports", Permission: "cdn:my-statistics:view"},
		{Key: "statistics-port-ranking", Path: "/statistics/port-ranking", Permission: "cdn:my-statistics:view"},
		{Key: "statistics-access-logs", Path: "/statistics/access-logs", Permission: "cdn:my-access-log:view"},
		{Key: "statistics-waf-logs", Path: "/statistics/waf-logs", Permission: "cdn:my-access-log:view"},
		{Key: "statistics-port-logs", Path: "/statistics/port-logs", Permission: "cdn:my-access-log:view"},
		{Key: "announcements", Path: "/announcements", Permission: "cdn:my-announcement:view"},
		{Key: "messages", Path: "/messages", Permission: "cdn:my-message:view"},
		{Key: "my-packages", Path: "/packages/mine", Permission: "cdn:my-user-package:view"},
		{Key: "buy-packages", Path: "/packages/buy", Permission: "cdn:my-package-catalog:view"},
		{Key: "traffic-packs", Path: "/packages/traffic", Permission: "cdn:my-user-package:view"},
		{Key: "package-usage", Path: "/packages/usage", Permission: "cdn:my-user-package:view"},
		{Key: "my-sites", Path: "/sites", Permission: "cdn:my-site:view"},
		{Key: "my-streams", Path: "/streams", Permission: "cdn:my-stream:view"},
		{Key: "my-cc", Path: "/cc", Permission: "cdn:my-cc:view"},
		{Key: "my-acl", Path: "/acl", Permission: "cdn:my-acl:view"},
		{Key: "my-waf", Path: "/waf", Permission: "cdn:my-waf:view"},
		{Key: "my-certificates", Path: "/certificates", Permission: "cdn:my-certificate:view"},
		{Key: "my-dns-apis", Path: "/dns-apis", Permission: "cdn:my-certificate:view"},
		{Key: "my-cache-tasks", Path: "/cache-tasks", Permission: "cdn:my-cache-task:view"},
		{Key: "my-bans", Path: "/bans", Permission: "cdn:my-ban:view"},
		{Key: "recharge", Path: "/finance/recharge", Permission: "cdn:my-finance:view"},
		{Key: "orders", Path: "/finance/orders", Permission: "cdn:my-finance:view"},
		{Key: "profile", Path: "/account/profile", Permission: "cdn:account:view"},
		{Key: "security", Path: "/account/security", Permission: "cdn:account:security"},
		{Key: "subscriptions", Path: "/account/subscriptions", Permission: "cdn:my-subscription:view"},
		{Key: "logs", Path: "/account/logs", Permission: "cdn:my-log:view"},
	}
	result := &pb.UserPortalNavigation{Account: a.Account, Portal: "user", Items: []*pb.PortalMenuItem{}}
	for _, item := range catalog {
		if a.Allows(item.Permission) {
			result.Items = append(result.Items, item)
		}
	}
	return result, nil
}
