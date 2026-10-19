package service

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"

	"entgo.io/ent/dialect/sql"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/types/known/emptypb"

	"cdn-go/app/admin/service/internal/data"

	adminV1 "cdn-go/api/gen/go/admin/service/v1"
	dictV1 "cdn-go/api/gen/go/dict/service/v1"

	"cdn-go/pkg/constants"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/middleware/auth"
)

type LanguageService struct {
	LicenseWriteGate
	adminV1.LanguageServiceHTTPServer

	log *bLogger.Helper

	languageRepo *data.LanguageRepo
}

func NewLanguageService(
	ctx *bootstrap.Context,
	languageRepo *data.LanguageRepo,
) *LanguageService {
	svc := &LanguageService{
		log:          ctx.NewLoggerHelper("language/service/admin-service"),
		languageRepo: languageRepo,
	}

	svc.init()

	return svc
}

func (s *LanguageService) init() {
	ctx := appViewer.NewSystemViewerContext(context.Background())
	if count, _ := s.languageRepo.Count(ctx, []func(s *sql.Selector){}); count == 0 {
		_ = s.createDefaultLanguage(ctx)
	}
}

func (s *LanguageService) List(ctx context.Context, req *paginationV1.PagingRequest) (*dictV1.ListLanguageResponse, error) {
	validated, err := prepareAdminList(req, "Language")
	if err != nil {
		return nil, err
	}
	req = validated

	resp, err := s.languageRepo.List(ctx, req)
	if err != nil {
		return nil, err
	}

	return resp, nil
}

func (s *LanguageService) Get(ctx context.Context, req *dictV1.GetLanguageRequest) (*dictV1.Language, error) {
	resp, err := s.languageRepo.Get(ctx, req)
	if err != nil {
		return nil, err
	}

	return resp, nil
}

func (s *LanguageService) Create(ctx context.Context, req *dictV1.CreateLanguageRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if req.Data == nil {
		return nil, dictV1.ErrorBadRequest("invalid parameter")
	}

	// 获取操作人信息
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}

	req.Data.CreatedBy = trans.Ptr(operator.UserId)

	if err = s.languageRepo.Create(ctx, req); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *LanguageService) Update(ctx context.Context, req *dictV1.UpdateLanguageRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if req.Data == nil {
		return nil, dictV1.ErrorBadRequest("invalid parameter")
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

	if err = s.languageRepo.Update(ctx, req); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *LanguageService) Delete(ctx context.Context, req *dictV1.DeleteLanguageRequest) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	if err := s.languageRepo.Delete(ctx, req); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

// createDefaultLanguage 创建默认语言
func (s *LanguageService) createDefaultLanguage(ctx context.Context) (err error) {
	for _, user := range constants.DefaultLanguages {
		if err = s.languageRepo.Create(ctx, &dictV1.CreateLanguageRequest{
			Data: user,
		}); err != nil {
			s.log.Errorf(ctx, "create default language err: %v", err)
			return err
		}
	}

	return err
}
