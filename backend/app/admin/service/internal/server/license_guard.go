package server

import (
	"context"

	"cdn-go/app/admin/service/internal/biz"
	idempotencyHeader "cdn-go/pkg/middleware/idempotency"
	"cdn-go/pkg/routepolicy"

	"github.com/go-kratos/kratos/v2/middleware"
)

func LicenseMiddleware(registry *routepolicy.Registry, checker biz.LicenseChecker) middleware.Middleware {
	preflight, supportsPreflight := checker.(interface{ CheckWritePreflight(context.Context) error })
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			route, ok := declaredRoute(ctx, registry)
			if !ok {
				return nil, biz.LicenseDenied()
			}
			if route.License == routepolicy.LicenseBusiness {
				var err error
				checksWriteInTransaction := financeWriteChecksLicenseInTransaction(route.Operation) ||
					packagePurchaseWriteChecksLicenseInTransaction(route.Operation) || packageChangeWriteChecksLicenseInTransaction(route.Operation)
				if supportsPreflight && idempotencyHeader.Key(ctx) != "" && checksWriteInTransaction {
					err = preflight.CheckWritePreflight(ctx)
				} else {
					err = biz.GuardBusiness(ctx, checker)
				}
				if err != nil {
					return nil, err
				}
			}
			return next(biz.WithLicenseAction(ctx, route.License), req)
		}
	}
}
