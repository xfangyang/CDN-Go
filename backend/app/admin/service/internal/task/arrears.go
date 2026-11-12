package task

import (
	"context"

	"cdn-go/app/admin/service/internal/biz"
)

const ArrearsType = "cdn:finance:arrears"

type ArrearsSweeper interface {
	SweepArrears(context.Context) error
}

func NewArrearsTask(repo ArrearsSweeper) func(context.Context, string, *struct{}) error {
	return func(ctx context.Context, _ string, _ *struct{}) error {
		err := repo.SweepArrears(ctx)
		if biz.IsLicenseReadOnly(err) {
			return nil
		}
		return err
	}
}
