package service

import (
	"context"
	"time"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/app/license/service/internal/biz"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type ReleaseServices struct {
	Releases    *biz.Releases
	Downloads   *biz.Downloads
	UploadLimit int64
	Report      func(error)
}

func (s *ReleaseServices) Error(err error) error {
	return (&ClientService{report: s.Report}).Error(err)
}

type ReleaseService struct{ S *ReleaseServices }

func (s *ReleaseService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListReleaseResponse, error) {
	if s.S == nil {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	if _, err := auth.FromContext(ctx); err != nil {
		return nil, err
	}
	result, err := s.S.Releases.List(ctx, r)
	return result, s.S.Error(err)
}
func (s *ReleaseService) Get(ctx context.Context, r *pb.GetReleaseRequest) (*pb.Release, error) {
	if s.S == nil {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	if _, err := auth.FromContext(ctx); err != nil {
		return nil, err
	}
	if r == nil || r.Id == 0 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	result, _, err := s.S.Releases.Verified(ctx, r.Id)
	if err != nil {
		return nil, s.S.Error(err)
	}
	return result.Metadata, nil
}

type StoreDownloadService struct{ S *ReleaseServices }

func (s *StoreDownloadService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListReleaseResponse, error) {
	if _, err := storeIdentity(ctx); err != nil {
		return nil, err
	}
	if s.S == nil {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	result, err := s.S.Releases.List(ctx, r)
	return result, s.S.Error(err)
}

type DownloadContext struct{ IP, Authorization string }
type downloadContextKey struct{}

func WithDownloadContext(ctx context.Context, value DownloadContext) context.Context {
	return context.WithValue(ctx, downloadContextKey{}, value)
}

type DownloadService struct{ S *ReleaseServices }

func (s *DownloadService) Token(ctx context.Context, r *pb.DownloadTokenRequest) (*pb.DownloadTokenResponse, error) {
	if s.S == nil {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	if _, ok := ctx.Value(downloadContextKey{}).(DownloadContext); !ok {
		return nil, biz.AdminError("FORBIDDEN")
	}
	result, err := s.S.Downloads.Token(ctx, r)
	return result, s.S.Error(err)
}
func (s *DownloadService) Releases(ctx context.Context, _ *emptypb.Empty) (*pb.ListReleaseResponse, error) {
	if s.S == nil {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	who, ok := ctx.Value(downloadContextKey{}).(DownloadContext)
	if !ok {
		return nil, biz.AdminError("FORBIDDEN")
	}
	result, err := s.S.Downloads.Recent(ctx, who.IP)
	return result, s.S.Error(err)
}
func (s *DownloadService) Manifest(ctx context.Context, r *pb.GetReleaseRequest) (*pb.Release, error) {
	if s.S == nil {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	who, ok := ctx.Value(downloadContextKey{}).(DownloadContext)
	if !ok {
		return nil, biz.AdminError("FORBIDDEN")
	}
	if r == nil || r.Id == 0 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	result, err := s.S.Downloads.Manifest(ctx, who.IP, who.Authorization, r.Id)
	return result, s.S.Error(err)
}

// NewDownloads centralizes a configurable short TTL without caching one-time token responses.
func NewDownloads(releases *biz.Releases, repo biz.DownloadRepository, now func() time.Time, ttl time.Duration) *biz.Downloads {
	return &biz.Downloads{Releases: releases, Repo: repo, Now: now, TTL: ttl}
}
