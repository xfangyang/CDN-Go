package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	permission "cdn-go/api/gen/go/permission/service/v1"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"testing"
)

func TestM207MenuPermissionKeepsGoWindAPIEncoding(t *testing.T) {
	page := &permission.Menu{Name: trans.Ptr("Analytics"), Component: trans.Ptr("dashboard/cdn/index.vue"), Path: trans.Ptr("/dashboard//analytics")}
	require.Equal(t, "cdn:overview:view", PortalMenuPermission(page))
	page.Component = trans.Ptr("dashboard/analytics/index.vue")
	require.Empty(t, PortalMenuPermission(page))
	page.Component = trans.Ptr("dashboard/cdn/index.vue")
	page.Name = trans.Ptr("test-only-custom")
	require.Empty(t, PortalMenuPermission(page))
}

type portalTestRepo struct{ err error }

func (r portalTestRepo) AdminOverview(_ context.Context, a PortalAccess) (*pb.AdminPortalOverview, error) {
	return &pb.AdminPortalOverview{Account: a.Account}, r.err
}
func (r portalTestRepo) UserOverview(_ context.Context, a PortalAccess) (*pb.UserPortalOverview, error) {
	return &pb.UserPortalOverview{Account: a.Account}, r.err
}
func TestM207PortalIdentityPermissionsAndNavigation_R_AUTH_01_08(t *testing.T) {
	ctx := context.Background()
	u := PortalUsecase{Repository: portalTestRepo{}}
	admin := PortalAccess{Account: &pb.MasterAccount{Id: 1, UserType: "ADMIN"}, Codes: []string{"cdn:overview:view"}}
	customer := PortalAccess{Account: &pb.MasterAccount{Id: 2, UserType: "CUSTOMER"}, Codes: []string{"cdn:portal:view", "cdn:my-message:view", "sys:platform_admin", "cdn:account:view:*"}}
	_, err := u.Admin(ctx, admin)
	require.NoError(t, err)
	_, err = u.User(ctx, customer)
	require.NoError(t, err)
	_, err = u.Admin(ctx, customer)
	require.Error(t, err)
	_, err = u.User(ctx, admin)
	require.Error(t, err)
	for _, a := range []PortalAccess{{}, {Account: &pb.MasterAccount{UserType: "CUSTOMER"}, Codes: customer.Codes}, {Account: customer.Account, Codes: []string{"cdn:portal:*"}}} {
		_, err := UserNavigation(a)
		require.Error(t, err)
	}
	nav, err := UserNavigation(customer)
	require.NoError(t, err)
	require.Equal(t, "user", nav.Portal)
	require.Equal(t, []*pb.PortalMenuItem{{Key: "overview", Path: "/", Permission: "cdn:portal:view"}, {Key: "messages", Path: "/messages", Permission: "cdn:my-message:view"}}, nav.Items)
	customer.Codes = append(customer.Codes, "cdn:account:view", "cdn:account:security", "cdn:my-announcement:view", "cdn:my-subscription:view", "cdn:my-log:view")
	nav, err = UserNavigation(customer)
	require.NoError(t, err)
	require.Len(t, nav.Items, 7)
	customer.Codes = append(customer.Codes, "cdn:my-user-package:view", "cdn:my-finance:view", "cdn:my-package-catalog:view")
	nav, err = UserNavigation(customer)
	require.NoError(t, err)
	require.Subset(t, nav.Items, []*pb.PortalMenuItem{
		{Key: "my-packages", Path: "/packages/mine", Permission: "cdn:my-user-package:view"},
		{Key: "buy-packages", Path: "/packages/buy", Permission: "cdn:my-package-catalog:view"},
		{Key: "traffic-packs", Path: "/packages/traffic", Permission: "cdn:my-user-package:view"},
		{Key: "package-usage", Path: "/packages/usage", Permission: "cdn:my-user-package:view"},
		{Key: "recharge", Path: "/finance/recharge", Permission: "cdn:my-finance:view"},
		{Key: "orders", Path: "/finance/orders", Permission: "cdn:my-finance:view"},
	})
	// M6-slice S7 / R-AUTH-08: site pages appear only with their own view codes.
	require.NotContains(t, nav.Items, &pb.PortalMenuItem{Key: "my-sites", Path: "/sites", Permission: "cdn:my-site:view"})
	customer.Codes = append(customer.Codes, "cdn:my-site:view", "cdn:my-stream:view", "cdn:my-cc:view", "cdn:my-acl:view", "cdn:my-certificate:view", "cdn:my-cache-task:view", "cdn:my-ban:view", "cdn:my-waf:view")
	nav, err = UserNavigation(customer)
	require.NoError(t, err)
	require.Subset(t, nav.Items, []*pb.PortalMenuItem{
		{Key: "my-sites", Path: "/sites", Permission: "cdn:my-site:view"},
		{Key: "my-certificates", Path: "/certificates", Permission: "cdn:my-certificate:view"},
		{Key: "my-dns-apis", Path: "/dns-apis", Permission: "cdn:my-certificate:view"},
		{Key: "my-cache-tasks", Path: "/cache-tasks", Permission: "cdn:my-cache-task:view"}, // M6-08
		{Key: "my-bans", Path: "/bans", Permission: "cdn:my-ban:view"},                      // M7-07
		{Key: "my-streams", Path: "/streams", Permission: "cdn:my-stream:view"},             // M6-09
		{Key: "my-cc", Path: "/cc", Permission: "cdn:my-cc:view"},                           // M7-01
		{Key: "my-acl", Path: "/acl", Permission: "cdn:my-acl:view"},                        // M7-06
		{Key: "my-waf", Path: "/waf", Permission: "cdn:my-waf:view"},                        // M7-09
	})
	failure := errors.New("test-only-database-unavailable")
	u.Repository = portalTestRepo{err: failure}
	_, err = u.Admin(ctx, admin)
	require.ErrorIs(t, err, failure)
	_, err = u.User(ctx, customer)
	require.ErrorIs(t, err, failure)
}
