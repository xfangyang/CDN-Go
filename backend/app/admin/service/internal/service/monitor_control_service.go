package service

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/monitorproto"
	"context"
	"errors"
	"time"
)

type MonitorControlService struct {
	Repo   *data.MonitorRepo
	Nonces monitorproto.NonceStore
	Now    func() time.Time
	Report func(error)
}

func (s *MonitorControlService) Authenticate(ctx context.Context, request monitorproto.Request) error {
	if s == nil || s.Repo == nil || s.Now == nil || s.Nonces == nil {
		return biz.MonitorFailure("UNAVAILABLE")
	}
	plain, e := s.Repo.Credential(ctx, request.PointID)
	if e != nil {
		return e
	}
	defer clear(plain)
	if e = monitorproto.Verify(ctx, request, plain, s.Now(), s.Nonces); e != nil {
		if errors.Is(e, monitorproto.ErrNonceStore) {
			if s.Report != nil {
				s.Report(e)
			}
			return biz.MonitorFailure("UNAVAILABLE")
		}
		return biz.MonitorFailure("AUTHENTICATION_FAILED")
	}
	return nil
}
