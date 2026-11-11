package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type MarketingRuleService struct {
	LicenseWriteGate
	admin.UnimplementedMarketingRuleServiceServer
	Repo *data.MarketingRepo
}

func (s *MarketingRuleService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListMarketingRulesResponse, error) {
	return s.Repo.ListMarketingRules(ctx, q)
}

func (s *MarketingRuleService) Get(ctx context.Context, q *pb.GetMarketingRuleRequest) (*pb.MarketingRule, error) {
	return s.Repo.GetMarketingRule(ctx, q.GetId())
}

func (s *MarketingRuleService) Create(ctx context.Context, q *pb.CreateMarketingRuleRequest) (*pb.MarketingRule, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.CreateMarketingRule(ctx, q)
}

func (s *MarketingRuleService) Update(ctx context.Context, q *pb.UpdateMarketingRuleRequest) (*pb.MarketingRule, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.UpdateMarketingRule(ctx, q)
}

func (s *MarketingRuleService) Enable(ctx context.Context, q *pb.ChangeMarketingRuleStatusRequest) (*pb.MarketingRule, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetMarketingRuleEnabled(ctx, q, true)
}

func (s *MarketingRuleService) Disable(ctx context.Context, q *pb.ChangeMarketingRuleStatusRequest) (*pb.MarketingRule, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetMarketingRuleEnabled(ctx, q, false)
}

type CouponService struct {
	LicenseWriteGate
	admin.UnimplementedCouponServiceServer
	Repo *data.MarketingRepo
}

func (s *CouponService) List(ctx context.Context, q *paging.PagingRequest) (*pb.ListCouponsResponse, error) {
	return s.Repo.ListCoupons(ctx, q)
}

func (s *CouponService) Get(ctx context.Context, q *pb.GetCouponRequest) (*pb.Coupon, error) {
	return s.Repo.GetCoupon(ctx, q.GetId())
}

func (s *CouponService) Create(ctx context.Context, q *pb.CreateCouponRequest) (*pb.Coupon, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.CreateCoupon(ctx, q)
}

func (s *CouponService) Update(ctx context.Context, q *pb.UpdateCouponRequest) (*pb.Coupon, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.UpdateCoupon(ctx, q)
}

func (s *CouponService) Enable(ctx context.Context, q *pb.ChangeCouponStatusRequest) (*pb.Coupon, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetCouponEnabled(ctx, q, true)
}

func (s *CouponService) Disable(ctx context.Context, q *pb.ChangeCouponStatusRequest) (*pb.Coupon, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	return s.Repo.SetCouponEnabled(ctx, q, false)
}

func (s *CouponService) ListUsages(ctx context.Context, q *paging.PagingRequest) (*pb.ListCouponUsagesResponse, error) {
	return s.Repo.ListCouponUsages(ctx, q)
}
