package task

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"
)

const LicenseCheckType = "cdn:license:check"

type LicenseTasks struct {
	Usecase *biz.LicenseUsecase
	Report  func(error)
}

func (t *LicenseTasks) Check(ctx context.Context, _ string, _ *struct{}) error {
	_, err := t.Usecase.Contact(ctx, "", false)
	if err != nil && t.Report != nil {
		t.Report(err)
	}
	return err
}
