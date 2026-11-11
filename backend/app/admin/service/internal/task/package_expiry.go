package task

import (
	"context"

	"cdn-go/app/admin/service/internal/biz"
)

const PackageExpiryType = "cdn:package:expiry"

type PackageExpirySweeper interface {
	SweepExpiry(context.Context) error
}

func NewPackageExpiryTask(repo PackageExpirySweeper) func(context.Context, string, *struct{}) error {
	return func(ctx context.Context, _ string, _ *struct{}) error {
		err := repo.SweepExpiry(ctx)
		if biz.IsLicenseReadOnly(err) {
			return nil // Resume from persisted timestamps when writes are allowed again.
		}
		return err
	}
}
