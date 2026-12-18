package task

import (
	"context"

	"cdn-go/app/admin/service/internal/biz"
)

// WafSyncType is the periodic sweep that fetches the WAF subscriptions that are due. / §9.14
const WafSyncType = "cdn:waf:sync"

type WafSyncSweeper interface {
	SweepSubscriptions(context.Context) error
}

func NewWafSyncTask(repo WafSyncSweeper) func(context.Context, string, *struct{}) error {
	return func(ctx context.Context, _ string, _ *struct{}) error {
		err := repo.SweepSubscriptions(ctx)
		if biz.IsLicenseReadOnly(err) {
			return nil // Subscriptions are due again once writes are allowed.
		}
		return err
	}
}
