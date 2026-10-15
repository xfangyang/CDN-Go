package service

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type TemplateService struct{ S *SellerServices }

func (s *TemplateService) List(ctx context.Context, r *paging.PagingRequest) (*pb.ListTemplateResponse, error) {
	out, err := s.S.Repo.ListTemplate(ctx, r)
	return out, s.S.Error(err)
}
func (s *TemplateService) Get(ctx context.Context, r *pb.GetTemplateRequest) (*pb.Template, error) {
	if r == nil || r.Id == 0 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.GetTemplate(ctx, r.Id)
	return out, s.S.Error(err)
}
func (s *TemplateService) Create(ctx context.Context, r *pb.CreateTemplateRequest) (*pb.Template, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if r == nil || r.Data == nil {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	out, err := s.S.Repo.CreateTemplate(ctx, id, r.Data)
	return out, s.S.Error(err)
}
func (s *TemplateService) Update(ctx context.Context, r *pb.UpdateTemplateRequest) (*pb.Template, error) {
	id, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.S.Repo.UpdateTemplate(ctx, id, r)
	return out, s.S.Error(err)
}
