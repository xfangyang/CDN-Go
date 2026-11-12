package logging

import (
	"context"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/middleware"
	kratoslogging "github.com/go-kratos/kratos/v2/middleware/logging"
	"github.com/go-kratos/kratos/v2/transport"
	"strings"
)

type hiddenSecurityRequest struct{}

func (hiddenSecurityRequest) Redact() string { return "[security request omitted]" }

func securityOperation(operation string) bool {
	operation = strings.ToLower(operation)
	// Checkout bodies include the server-issued confirmation and optional coupon.
	if strings.Contains(operation, "mypackagepurchaseservice/") {
		return true
	}
	// Deletion and package change submissions carry server-issued confirmations.
	if strings.HasSuffix(operation, ".userpackageservice/delete") ||
		strings.HasSuffix(operation, ".packagechangeservice/apply") ||
		strings.HasSuffix(operation, ".mypackagechangeservice/apply") {
		return true
	}
	for _, marker := range []string{"masterlicenseservice/activate", "authenticationservice/", "userauthservice/", "registrationservice/", "settingservice/updatemail", "settingservice/updatesection", "bindcontact", "verifycontact", "mfa", "enroll", "password", "userservice/create", "userservice/update", "customerservice/create", "customerservice/update", "notificationchannelservice/create", "notificationchannelservice/update", "notificationchannelservice/sendtest", "notificationruleservice/testdispatch", "notificationservice/send", "dnsaccountservice/create", "dnsaccountservice/update"} {
		if strings.Contains(operation, marker) {
			return true
		}
	}
	return false
}

// Transport omits security bodies, including values mutated by handlers. / 认证正文不进入传输日志。
func Transport(logger log.Logger) middleware.Middleware {
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			if tr, ok := transport.FromServerContext(ctx); ok {
				if securityOperation(tr.Operation()) {
					return kratoslogging.Server(logger)(func(ctx context.Context, _ any) (any, error) { return next(ctx, req) })(ctx, hiddenSecurityRequest{})
				}
			}
			return kratoslogging.Server(logger)(next)(ctx, req)
		}
	}
}
