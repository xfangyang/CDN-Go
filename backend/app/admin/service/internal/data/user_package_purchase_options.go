package data

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/trafficpack"
	"cdn-go/app/admin/service/internal/data/ent/upgradepack"

	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// PurchaseOptions exposes current renewal eligibility and allowances for one
// owned package. U-076 uses the current plan without requiring catalog visibility.
func (r *UserPackageRepo) PurchaseOptions(ctx context.Context, owner uint32, id uint64) (*pb.UserPackagePurchaseOptions, error) {
	if owner == 0 {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	client := r.dns.Nodes.client
	pkg, err := readUserPackage(ctx, client, id, owner)
	if err != nil {
		return nil, err
	}
	now := r.dns.Nodes.Now()
	base, err := soldPackageBaseSnapshot(pkg)
	if err != nil {
		return nil, err
	}
	grants, err := readActiveUpgrades(ctx, client, pkg, now)
	if err != nil {
		return nil, err
	}
	quota, err := biz.SumPackageUpgrades(grants)
	if err != nil {
		return nil, err
	}
	effective, err := quota.ApplyTo(base)
	if err != nil {
		return nil, err
	}
	result := &pb.UserPackagePurchaseOptions{
		NextResetAt: timestamppb.New(biz.PackageNextMonthStart(now, r.zone)), EffectiveSnapshot: effective,
	}
	plan, err := renewalSalePlan(ctx, client, owner, pkg.PlanID)
	if kerrors.Reason(err) == "USER_PACKAGE_NOT_AVAILABLE" {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	for _, period := range []pb.PackageBillingPeriod{
		pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH,
		pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER,
		pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_YEAR,
	} {
		if planPeriodPrice(plan, period) != nil {
			result.RenewalPeriods = append(result.RenewalPeriods, period)
		}
	}
	return result, nil
}

func (r *PackageEntitlementsRepo) ownedPackPackage(ctx context.Context, owner uint32, id uint64) (*ent.UserPackage, error) {
	if owner == 0 {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	return readUserPackage(ctx, r.nodes.client, id, owner)
}

func packagePackPaging(req *pb.ListUserPackagePacksRequest) *paging.PagingRequest {
	if query := req.GetPaging(); query != nil {
		return query
	}
	return &paging.PagingRequest{}
}

func preparePackagePackOfferPage(req *pb.ListUserPackagePacksRequest, fields, projection []string) (*paging.PagingRequest, error) {
	query := packagePackPaging(req)
	// Offers are catalog rows with no user_id column. The caller separately
	// verifies ownership of the selected package and uses its plan in SQL.
	if query.GetNoPaging() || query.Offset != nil || query.Limit != nil || query.Token != nil {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	return prepareEntitlementList(query, fields, projection, 0)
}

func packPlanOffer(selector *entsql.Selector, column string, planID uint64) {
	planIDs := selector.C(column)
	selector.Where(entsql.Or(sqljson.LenEQ(planIDs, 0), sqljson.ValueContains(planIDs, planID)))
}

func (r *PackageEntitlementsRepo) ListTrafficPackOffers(ctx context.Context, owner uint32, req *pb.ListUserPackagePacksRequest) (*pb.ListUserPackageTrafficPackOffersResponse, error) {
	pkg, err := r.ownedPackPackage(ctx, owner, req.GetId())
	if err != nil {
		return nil, err
	}
	q, err := preparePackagePackOfferPage(req, []string{"id", "name"}, []string{"id", "name", "traffic_bytes", "valid_days", "price"})
	if err != nil {
		return nil, err
	}
	if !packageTermContains(pkg, r.nodes.Now()) {
		return &pb.ListUserPackageTrafficPackOffersResponse{}, nil
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.TrafficPack.Query().Where(trafficpack.EnabledEQ(true), func(s *entsql.Selector) {
		packPlanOffer(s, trafficpack.FieldPlanIds, pkg.PlanID)
	})
	rows, total, err := readTrafficPacks(ctx, query, q)
	if err != nil {
		return nil, err
	}
	result := &pb.ListUserPackageTrafficPackOffersResponse{Total: total}
	for _, row := range rows {
		item := &pb.UserPackageTrafficPackOffer{
			Id: row.ID, Name: row.Name, TrafficBytes: row.TrafficBytes, ValidDays: row.ValidDays, Price: row.Price.Decimal().StringFixed(6),
		}
		applyDTOFieldMask(item, mask)
		result.Items = append(result.Items, item)
	}
	return result, nil
}

func (r *PackageEntitlementsRepo) ListUpgradePackOffers(ctx context.Context, owner uint32, req *pb.ListUserPackagePacksRequest) (*pb.ListUserPackageUpgradePackOffersResponse, error) {
	pkg, err := r.ownedPackPackage(ctx, owner, req.GetId())
	if err != nil {
		return nil, err
	}
	q, err := preparePackagePackOfferPage(req, []string{"id", "name", "type"}, []string{"id", "name", "type", "quantity", "price"})
	if err != nil {
		return nil, err
	}
	if !packageTermContains(pkg, r.nodes.Now()) {
		return &pb.ListUserPackageUpgradePackOffersResponse{}, nil
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.UpgradePack.Query().Where(upgradepack.EnabledEQ(true), func(s *entsql.Selector) {
		packPlanOffer(s, upgradepack.FieldPlanIds, pkg.PlanID)
	})
	rows, total, err := readUpgradePacks(ctx, query, q)
	if err != nil {
		return nil, err
	}
	result := &pb.ListUserPackageUpgradePackOffersResponse{Total: total}
	for _, row := range rows {
		item := &pb.UserPackageUpgradePackOffer{
			Id: row.ID, Name: row.Name, Type: upgradePackType(string(row.Type)), Quantity: row.Quantity, Price: row.Price.Decimal().StringFixed(6),
		}
		applyDTOFieldMask(item, mask)
		result.Items = append(result.Items, item)
	}
	return result, nil
}

func (r *PackageEntitlementsRepo) ListPackageOwnedTrafficPacks(ctx context.Context, owner uint32, req *pb.ListUserPackagePacksRequest) (*pb.ListOwnedTrafficPacksResponse, error) {
	pkg, err := r.ownedPackPackage(ctx, owner, req.GetId())
	if err != nil {
		return nil, err
	}
	rows, total, mask, err := r.readSoldTrafficPacks(ctx, packagePackPaging(req), owner, pkg.ID)
	if err != nil {
		return nil, err
	}
	result := &pb.ListOwnedTrafficPacksResponse{Total: total}
	now := r.nodes.Now()
	for _, row := range rows {
		available := row.RemainingBytes
		if now.Before(row.PurchasedAt) || !now.Before(row.ExpiresAt) {
			available = 0
		}
		item := &pb.OwnedTrafficPack{
			Id: row.ID, Name: row.Name, TrafficBytes: row.TrafficBytes, RemainingBytes: available,
			PurchasedAt: timestamppb.New(row.PurchasedAt), ExpiresAt: timestamppb.New(row.ExpiresAt), OrderId: row.OrderID,
		}
		applyDTOFieldMask(item, mask)
		result.Items = append(result.Items, item)
	}
	return result, nil
}

func (r *PackageEntitlementsRepo) ListPackageOwnedUpgradePacks(ctx context.Context, owner uint32, req *pb.ListUserPackagePacksRequest) (*pb.ListOwnedUpgradePacksResponse, error) {
	pkg, err := r.ownedPackPackage(ctx, owner, req.GetId())
	if err != nil {
		return nil, err
	}
	rows, total, mask, err := r.readSoldUpgradePacks(ctx, packagePackPaging(req), owner, pkg.ID)
	if err != nil {
		return nil, err
	}
	result := &pb.ListOwnedUpgradePacksResponse{Total: total}
	for _, row := range rows {
		parent, err := row.Edges.UserPackageOrErr()
		if err != nil {
			return nil, err
		}
		item := &pb.OwnedUpgradePack{
			Id: row.ID, Name: row.Name, Type: upgradePackType(string(row.Type)), Quantity: row.Quantity,
			PurchasedAt: timestamppb.New(row.PurchasedAt), ExpiresAt: timestamppb.New(parent.ExpiresAt), OrderId: row.OrderID,
		}
		applyDTOFieldMask(item, mask)
		result.Items = append(result.Items, item)
	}
	return result, nil
}
