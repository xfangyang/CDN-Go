package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/listquery"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	pagingv1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

// Each portal gets its own instance with the matching authentication scope.
type PackageChangeService struct {
	admin.UnimplementedPackageChangeServiceServer
	user.UnimplementedMyPackageChangeServiceServer
	Repo           *data.PackageChangeRepo
	Switch         *data.UserPackageRepo
	CustomerPortal bool
}

func (s *PackageChangeService) actor(ctx context.Context) (data.PackageChangeActor, error) {
	if s.CustomerPortal {
		uid, err := customerOperator(ctx)
		return data.PackageChangeActor{OperatorID: uid, CustomerID: uid}, err
	}
	uid, err := financeAdmin(ctx)
	return data.PackageChangeActor{OperatorID: uid}, err
}

func packageChangePage(q *pb.ListPackageChangeRequest) (offset, limit int, err error) {
	paging := q.GetPaging()
	if paging == nil {
		paging = &pagingv1.PagingRequest{}
	}
	if paging.GetNoPaging() || paging.Offset != nil || paging.Limit != nil || paging.Token != nil {
		return 0, 0, kerrors.BadRequest("PACKAGE_CHANGE_INVALID_REQUEST", "请选择有效的页码和每页数量")
	}
	checked, err := listquery.Prepare(paging, listquery.Policy{}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return 0, 0, err
	}
	limit = int(checked.GetPageSize())
	return int(checked.GetPage()-1) * limit, limit, nil
}

func (s *PackageChangeService) ListTerms(ctx context.Context, q *pb.ListPackageChangeRequest) (*pb.ListUserPackageTermsResponse, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	offset, limit, err := packageChangePage(q)
	if err != nil {
		return nil, err
	}
	rows, total, err := s.Repo.Terms(ctx, actor, q.GetId(), offset, limit)
	if err != nil {
		return nil, err
	}
	result := &pb.ListUserPackageTermsResponse{Items: make([]*pb.UserPackageTerm, 0, len(rows)), Total: total}
	for _, row := range rows {
		result.Items = append(result.Items, data.UserPackageTermDTO(row))
	}
	return result, nil
}

func (s *PackageChangeService) ListChanges(ctx context.Context, q *pb.ListPackageChangeRequest) (*pb.ListPackageChangesResponse, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	offset, limit, err := packageChangePage(q)
	if err != nil {
		return nil, err
	}
	rows, total, err := s.Repo.Changes(ctx, actor, q.GetId(), offset, limit)
	if err != nil {
		return nil, err
	}
	result := &pb.ListPackageChangesResponse{Items: make([]*pb.PackageChange, 0, len(rows)), Total: total}
	for _, row := range rows {
		result.Items = append(result.Items, s.Repo.PackageChangeHistoryDTO(row, !s.CustomerPortal))
	}
	return result, nil
}

func (s *PackageChangeService) ListTargets(ctx context.Context, q *pb.ListPackageChangeRequest) (*pb.ListPackageChangeTargetsResponse, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	offset, limit, err := packageChangePage(q)
	if err != nil {
		return nil, err
	}
	rows, total, err := s.Repo.Candidates(ctx, actor, q.GetId(), offset, limit)
	if err != nil {
		return nil, err
	}
	result := &pb.ListPackageChangeTargetsResponse{Items: make([]*pb.PackageChangeTarget, 0, len(rows)), Total: total}
	for _, row := range rows {
		result.Items = append(result.Items, &pb.PackageChangeTarget{
			PlanId: row.Plan.ID, Name: row.Plan.Name, Mode: row.Mode, Available: row.Available,
		})
	}
	return result, nil
}

func (s *PackageChangeService) Quote(ctx context.Context, q *pb.QuotePackageChangeRequest) (*pb.PackageChangeQuote, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	preview, err := s.Repo.Preview(ctx, actor, data.PackageChangeRequest{
		UserPackageID: q.GetId(), TargetPlanID: q.GetTargetPlanId(), Revision: q.GetRevision(), Waive: q.GetWaive(),
	})
	if err != nil {
		return nil, err
	}
	return data.PackageChangeQuoteDTO(preview), nil
}

func (s *PackageChangeService) Apply(ctx context.Context, q *pb.ApplyPackageChangeRequest) (*pb.PackageChangeResult, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	return s.Repo.Apply(ctx, actor, q)
}

func (s *PackageChangeService) Retry(ctx context.Context, q *pb.RetryPackageChangeRequest) (*pb.PackageChange, error) {
	if s.CustomerPortal || s.Switch == nil {
		return nil, kerrors.Forbidden("PACKAGE_SWITCH_RETRY_FORBIDDEN", "只有管理员可以重试套餐线路切换")
	}
	operator, err := financeAdmin(ctx)
	if err != nil {
		return nil, err
	}
	row, err := s.Switch.RetryPackageSwitch(ctx, q.GetId(), q.GetChangeId(), operator)
	if err != nil {
		return nil, err
	}
	return s.Repo.PackageChangeHistoryDTO(row, true), nil
}
