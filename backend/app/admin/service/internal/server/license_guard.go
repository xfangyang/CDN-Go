package server

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/routepolicy"
	"context"
	"github.com/go-kratos/kratos/v2/middleware"
)

func LicenseMiddleware(registry *routepolicy.Registry, checker biz.LicenseChecker) middleware.Middleware {
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			route, ok := declaredRoute(ctx, registry)
			if !ok {
				return nil, biz.LicenseDenied()
			}
			if route.License == routepolicy.LicenseBusiness {
				if err := biz.GuardBusiness(ctx, checker); err != nil {
					return nil, err
				}
			}
			return next(biz.WithLicenseAction(ctx, route.License), req)
		}
	}
}
