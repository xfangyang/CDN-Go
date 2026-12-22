package task

import (
	"context"

	"cdn-go/app/admin/service/internal/biz"
)

// LogDownloadType is the periodic sweep that builds requested log files and removes expired ones. / §11.3
const LogDownloadType = "cdn:log:download"

type LogDownloadWorker interface {
	Work(context.Context) error
}

func NewLogDownloadTask(worker LogDownloadWorker) func(context.Context, string, *struct{}) error {
	return func(ctx context.Context, _ string, _ *struct{}) error {
		err := worker.Work(ctx)
		if biz.IsLicenseReadOnly(err) {
			return nil // Waiting requests are built once writes are allowed.
		}
		return err
	}
}
