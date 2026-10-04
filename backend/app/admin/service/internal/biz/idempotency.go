// Package biz 提供主控业务接入，不承载公共幂等算法。 / Package biz adapts master business calls without duplicating common idempotency logic.
package biz

import (
	"context"
	"errors"

	cdnv1 "cdn-go/api/gen/go/cdn/admin/service/v1"
	"cdn-go/pkg/apicontract"
	"cdn-go/pkg/idempotency"
	idempotencyHeader "cdn-go/pkg/middleware/idempotency"
)

// Idempotent 在调用方的事务中执行，身份须由认证流程验证。 / Idempotent runs in the caller's transaction with an authenticated identity.
func Idempotent(ctx context.Context, executor *idempotency.Executor, repo idempotency.Repository, identity idempotency.Identity, action string, normalized []byte, authorize func(context.Context) error, work func(context.Context) ([]byte, error)) (idempotency.Outcome, error) {
	result, err := executor.Execute(ctx, repo, idempotency.Request{Identity: identity, Key: idempotencyHeader.Key(ctx), Action: action, Normalized: normalized}, authorize, work)
	switch {
	case errors.Is(err, idempotency.ErrInvalid):
		return idempotency.Outcome{}, apicontract.InvalidArgument("请求参数无效").WithCause(err)
	case errors.Is(err, idempotency.ErrConflict):
		return idempotency.Outcome{}, apicontract.Error(cdnv1.CdnAdminErrorReason_CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_CONFLICT).WithCause(err)
	case errors.Is(err, idempotency.ErrInProgress):
		return idempotency.Outcome{}, apicontract.Error(cdnv1.CdnAdminErrorReason_CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_IN_PROGRESS).WithCause(err)
	default:
		return result, err
	}
}
