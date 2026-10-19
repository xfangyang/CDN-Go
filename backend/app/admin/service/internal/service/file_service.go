package service

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/types/known/emptypb"

	"cdn-go/app/admin/service/internal/data"

	adminV1 "cdn-go/api/gen/go/admin/service/v1"
	storageV1 "cdn-go/api/gen/go/storage/service/v1"

	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/oss"
)

type FileService struct {
	LicenseWriteGate
	adminV1.FileServiceHTTPServer

	log *bLogger.Helper

	fileRepo *data.FileRepo
	mc       oss.Store
}

func NewFileService(
	ctx *bootstrap.Context,
	fileRepo *data.FileRepo,
	mc oss.Store,
) *FileService {
	return &FileService{
		log:      ctx.NewLoggerHelper("file/service/admin-service"),
		fileRepo: fileRepo,
		mc:       mc,
	}
}

func (s *FileService) List(ctx context.Context, req *paginationV1.PagingRequest) (*storageV1.ListFileResponse, error) {
	validated, err := prepareAdminList(req, "File")
	if err != nil {
		return nil, err
	}
	req = validated

	return s.fileRepo.List(ctx, req)
}

func (s *FileService) Get(ctx context.Context, req *storageV1.GetFileRequest) (*storageV1.File, error) {
	return s.fileRepo.Get(ctx, req)
}

func (s *FileService) Create(ctx context.Context, req *storageV1.CreateFileRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}

	// 获取操作人信息
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}

	req.Data.CreatedBy = trans.Ptr(operator.UserId)

	if err = s.fileRepo.Create(ctx, req); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *FileService) Update(ctx context.Context, req *storageV1.UpdateFileRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}

	// 获取操作人信息
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}

	req.Data.Id = trans.Ptr(req.GetId())

	req.Data.UpdatedBy = trans.Ptr(operator.UserId)
	if req.UpdateMask != nil {
		req.UpdateMask.Paths = append(req.UpdateMask.Paths, "updated_by")
	}

	if err = s.fileRepo.Update(ctx, req); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *FileService) Delete(ctx context.Context, req *storageV1.DeleteFileRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	f, err := s.fileRepo.Get(ctx, &storageV1.GetFileRequest{
		QueryBy: &storageV1.GetFileRequest_Id{Id: req.GetId()},
	})
	if err != nil {
		return nil, err
	}

	if err = s.fileRepo.Delete(ctx, req); err != nil {
		return nil, err
	}

	if err = s.mc.DeleteFile(ctx,
		f.GetBucketName(),
		joinObjectPath(f.GetFileDirectory(), f.GetSaveFileName()),
	); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}
