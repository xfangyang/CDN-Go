package task

import (
	"context"

	"cdn-go/app/admin/service/internal/biz"
)

const PackageUsageType = "cdn:package:usage"

type PackageUsageSweeper interface {
	SweepPackageUsage(context.Context) error
}

func NewPackageUsageTask(repo PackageUsageSweeper) func(context.Context, string, *struct{}) error {
	return func(ctx context.Context, _ string, _ *struct{}) error {
		err := repo.SweepPackageUsage(ctx)
		if biz.IsLicenseReadOnly(err) {
			return nil // The dirty queue and due timestamps remain available.
		}
		return err
	}
}
