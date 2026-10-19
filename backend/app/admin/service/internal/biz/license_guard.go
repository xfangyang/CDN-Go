package biz

import (
	"cdn-go/pkg/routepolicy"
	"context"
	kerrors "github.com/go-kratos/kratos/v2/errors"
)

type LicenseChecker interface{ CheckWrite(context.Context) error }

func LicenseDenied() error {
	return kerrors.Forbidden("LICENSE_READ_ONLY", "授权当前为只读模式")
}

// GuardBusiness is also called by repositories/tasks, independent of HTTP. / R-LIC-05：非 HTTP 调用同样受守卫保护。
func GuardBusiness(ctx context.Context, g LicenseChecker) error {
	if g == nil {
		return nil
	}
	return g.CheckWrite(ctx)
}

type licenseActionKey struct{}

// WithLicenseAction is internal intent, never decoded from headers or client input. / 许可例外不取自请求参数。
func WithLicenseAction(ctx context.Context, action routepolicy.LicenseAction) context.Context {
	return context.WithValue(ctx, licenseActionKey{}, action)
}
func LicenseAction(ctx context.Context) routepolicy.LicenseAction {
	a, _ := ctx.Value(licenseActionKey{}).(routepolicy.LicenseAction)
	return a
}

type taskLifecycleKey struct{}

func WithTaskLifecycle(ctx context.Context) context.Context {
	return context.WithValue(ctx, taskLifecycleKey{}, true)
}
func TaskLifecycle(ctx context.Context) bool { v, _ := ctx.Value(taskLifecycleKey{}).(bool); return v }
func IsLicenseReadOnly(err error) bool {
	return err != nil && kerrors.Reason(err) == "LICENSE_READ_ONLY"
}

type TaskPaused struct{}

func (*TaskPaused) Error() string { return "LICENSE_READ_ONLY" }
