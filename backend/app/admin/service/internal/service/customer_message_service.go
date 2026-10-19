package service

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type CdnMessageService struct {
	admin.UnimplementedCustomerMessageServiceServer
	repo *data.SystemRepo
}

func NewCdnMessageService(repo *data.SystemRepo) *CdnMessageService {
	return &CdnMessageService{repo: repo}
}
func (s *CdnMessageService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListCustomerMessagesResponse, error) {
	return s.repo.ListCustomerMessages(ctx, req, 0)
}
func (s *CdnMessageService) Get(ctx context.Context, req *pb.GetCustomerMessageRequest) (*pb.CdnMessage, error) {
	return s.repo.GetCustomerMessage(ctx, req.GetId(), 0)
}

type UserMessageService struct {
	LicenseWriteGate
	user.UnimplementedCustomerMessageServiceServer
	repo *data.SystemRepo
}

func NewUserMessageService(repo *data.SystemRepo) *UserMessageService {
	return &UserMessageService{repo: repo}
}
func (s *UserMessageService) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListCustomerMessagesResponse, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListCustomerMessages(ctx, req, uint64(uid))
}
func (s *UserMessageService) Get(ctx context.Context, req *pb.GetCustomerMessageRequest) (*pb.CdnMessage, error) {
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.GetCustomerMessage(ctx, req.GetId(), uint64(uid))
}
func (s *UserMessageService) MarkRead(ctx context.Context, req *pb.GetCustomerMessageRequest) (*pb.CdnMessage, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.MarkCustomerMessageRead(ctx, req.GetId(), uint64(uid))
}
func (s *UserMessageService) MarkAllRead(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	uid, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.repo.MarkAllCustomerMessagesRead(ctx, uint64(uid)); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
