package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type FinanceService struct {
	admin.UnimplementedFinanceServiceServer
	Repo *data.FinanceRepo
}

func financeAdmin(ctx context.Context) (uint32, error) {
	actor, err := auth.FromContext(ctx)
	if err != nil {
		return 0, err
	}
	if actor.Audience != appjwt.AudienceAdmin || actor.UserType != appjwt.UserTypeAdmin || actor.UserId == 0 {
		return 0, biz.CustomerError("FORBIDDEN")
	}
	return actor.UserId, nil
}

func (s *FinanceService) ListWallets(ctx context.Context, q *paging.PagingRequest) (*pb.ListPaymentWalletsResponse, error) {
	return s.Repo.ListWallets(ctx, q)
}

func (s *FinanceService) GetWallet(ctx context.Context, q *pb.GetPaymentWalletRequest) (*pb.PaymentWallet, error) {
	return s.Repo.GetWallet(ctx, q.GetId())
}

func (s *FinanceService) CreateWallet(ctx context.Context, q *pb.CreatePaymentWalletRequest) (*pb.PaymentWallet, error) {
	actor, err := financeAdmin(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.CreateWallet(ctx, actor, q)
}

func (s *FinanceService) UpdateWallet(ctx context.Context, q *pb.UpdatePaymentWalletRequest) (*pb.PaymentWallet, error) {
	actor, err := financeAdmin(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.UpdateWallet(ctx, actor, q)
}

func (s *FinanceService) ListOrders(ctx context.Context, q *paging.PagingRequest) (*pb.ListAdminOrdersResponse, error) {
	return s.Repo.ListOrders(ctx, q)
}

func (s *FinanceService) GetOrder(ctx context.Context, q *pb.GetOrderRequest) (*pb.AdminOrder, error) {
	return s.Repo.GetOrder(ctx, q.GetId())
}

func (s *FinanceService) ApproveRecharge(ctx context.Context, q *pb.ApproveRechargeRequest) (*pb.AdminOrder, error) {
	actor, err := financeAdmin(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.ApproveRecharge(ctx, actor, q)
}

func (s *FinanceService) RejectRecharge(ctx context.Context, q *pb.RejectRechargeRequest) (*pb.AdminOrder, error) {
	actor, err := financeAdmin(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.RejectRecharge(ctx, actor, q)
}

func (s *FinanceService) ListBalanceTxns(ctx context.Context, q *paging.PagingRequest) (*pb.ListAdminBalanceTxnsResponse, error) {
	return s.Repo.ListBalanceTxns(ctx, q)
}

func (s *FinanceService) GetBalance(ctx context.Context, q *pb.GetBalanceRequest) (*pb.Balance, error) {
	return s.Repo.GetBalance(ctx, q.GetUserId())
}

func (s *FinanceService) AdjustBalance(ctx context.Context, q *pb.AdjustBalanceRequest) (*pb.AdminBalanceTxn, error) {
	actor, err := financeAdmin(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.AdjustBalance(ctx, actor, q)
}

func (s *FinanceService) RechargeStatistics(ctx context.Context, q *pb.RechargeStatisticsRequest) (*pb.RechargeStatisticsResponse, error) {
	return s.Repo.RechargeStatistics(ctx, q)
}

func (s *FinanceService) GetRechargeStatisticsTimeZone(ctx context.Context, _ *emptypb.Empty) (*pb.RechargeStatisticsTimeZoneResponse, error) {
	return s.Repo.GetRechargeStatisticsTimeZone(ctx)
}

type MyFinanceService struct {
	user.UnimplementedMyFinanceServiceServer
	Repo *data.FinanceRepo
}

func (s *MyFinanceService) ListWallets(ctx context.Context, q *paging.PagingRequest) (*pb.ListPaymentDestinationsResponse, error) {
	if _, err := customerOperator(ctx); err != nil {
		return nil, err
	}
	return s.Repo.ListPaymentDestinations(ctx, q)
}

func (s *MyFinanceService) ListOrders(ctx context.Context, q *paging.PagingRequest) (*pb.ListOrdersResponse, error) {
	actor, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.ListOwnOrders(ctx, actor, q)
}

func (s *MyFinanceService) GetOrder(ctx context.Context, q *pb.GetOrderRequest) (*pb.Order, error) {
	actor, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.GetOwnOrder(ctx, actor, q.GetId())
}

func (s *MyFinanceService) CreateRecharge(ctx context.Context, q *pb.CreateRechargeRequest) (*pb.Order, error) {
	actor, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.CreateRecharge(ctx, actor, q)
}

func (s *MyFinanceService) SubmitRechargeProof(ctx context.Context, q *pb.SubmitRechargeProofRequest) (*pb.Order, error) {
	actor, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.SubmitRechargeProof(ctx, actor, q)
}

func (s *MyFinanceService) CancelRecharge(ctx context.Context, q *pb.CancelRechargeRequest) (*pb.Order, error) {
	actor, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.CancelRecharge(ctx, actor, q)
}

func (s *MyFinanceService) ListBalanceTxns(ctx context.Context, q *paging.PagingRequest) (*pb.ListBalanceTxnsResponse, error) {
	actor, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.ListOwnBalanceTxns(ctx, actor, q)
}

func (s *MyFinanceService) GetBalance(ctx context.Context, _ *emptypb.Empty) (*pb.Balance, error) {
	actor, err := customerOperator(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.GetBalance(ctx, uint64(actor))
}
