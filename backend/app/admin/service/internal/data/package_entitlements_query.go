package data

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/trafficpack"
	"cdn-go/app/admin/service/internal/data/ent/upgradepack"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/app/admin/service/internal/data/ent/usertrafficpack"
	"cdn-go/app/admin/service/internal/data/ent/userupgradepack"
	"cdn-go/pkg/listquery"

	"entgo.io/ent/dialect/sql"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var entitlementIDs = map[string]int{
	"id": 63, "user_id": 32, "user_package_id": 63,
	"order_id": 63, "upgrade_pack_id": 63, "traffic_pack_id": 63,
}

func prepareEntitlementList(req *paging.PagingRequest, fields, projection []string, owner uint32) (*paging.PagingRequest, error) {
	scope := listquery.Scope{Portal: "admin"}
	if owner != 0 {
		scope = listquery.Scope{Portal: "user", UserID: uint64(owner)}
	}
	return listquery.Prepare(req, listquery.Policy{
		FilterFields: fields, SortFields: fields, ProjectFields: projection, UnsignedFields: entitlementIDs,
	}, scope)
}

func (r *PackageEntitlementsRepo) ListUpgradePacks(ctx context.Context, req *paging.PagingRequest) (*pb.ListUpgradePacksResponse, error) {
	q, err := prepareEntitlementList(req, []string{"id", "name", "enabled", "type", "created_at"}, upgradepack.Columns, 0)
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.UpgradePack.Query()
	rows, total, err := readUpgradePacks(ctx, query, q)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.UpgradePack, 0, len(rows))
	for _, row := range rows {
		item := upgradePackDTO(row)
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListUpgradePacksResponse{Items: items, Total: total}, nil
}

func readUpgradePacks(ctx context.Context, query *ent.UpgradePackQuery, q *paging.PagingRequest) ([]*ent.UpgradePack, uint64, error) {
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(upgradepack.ByID())
	}
	repo := crud.NewRepository[ent.UpgradePackQuery, ent.UpgradePackSelect, ent.UpgradePackCreate, ent.UpgradePackCreateBulk,
		ent.UpgradePackUpdate, ent.UpgradePackUpdateOne, ent.UpgradePackDelete, predicate.UpgradePack, pb.UpgradePack, ent.UpgradePack](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	if err != nil {
		return nil, 0, err
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	return rows, uint64(total), err
}

func (r *PackageEntitlementsRepo) ListTrafficPacks(ctx context.Context, req *paging.PagingRequest) (*pb.ListTrafficPacksResponse, error) {
	q, err := prepareEntitlementList(req, []string{"id", "name", "enabled", "created_at"}, trafficpack.Columns, 0)
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.TrafficPack.Query()
	rows, total, err := readTrafficPacks(ctx, query, q)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.TrafficPack, 0, len(rows))
	for _, row := range rows {
		item := trafficPackDTO(row)
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListTrafficPacksResponse{Items: items, Total: total}, nil
}

func readTrafficPacks(ctx context.Context, query *ent.TrafficPackQuery, q *paging.PagingRequest) ([]*ent.TrafficPack, uint64, error) {
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(trafficpack.ByID())
	}
	repo := crud.NewRepository[ent.TrafficPackQuery, ent.TrafficPackSelect, ent.TrafficPackCreate, ent.TrafficPackCreateBulk,
		ent.TrafficPackUpdate, ent.TrafficPackUpdateOne, ent.TrafficPackDelete, predicate.TrafficPack, pb.TrafficPack, ent.TrafficPack](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	if err != nil {
		return nil, 0, err
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	return rows, uint64(total), err
}

func (r *PackageEntitlementsRepo) readSoldUpgradePacks(ctx context.Context, req *paging.PagingRequest, owner uint32, packageID uint64) ([]*ent.UserUpgradePack, uint64, *fieldmaskpb.FieldMask, error) {
	fields := []string{"id", "name", "user_package_id", "upgrade_pack_id", "order_id", "purchased_at"}
	projection := []string{"id", "name", "user_package_id", "upgrade_pack_id", "order_id", "purchased_at", "type", "quantity", "expires_at"}
	if owner == 0 {
		fields = append(fields, "user_id")
		projection = append(projection, "user_id")
	}
	if packageID != 0 {
		projection = []string{"id", "name", "order_id", "purchased_at", "type", "quantity", "expires_at"}
	}
	q, err := prepareEntitlementList(req, fields, projection, owner)
	if err != nil {
		return nil, 0, nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.UserUpgradePack.Query()
	if owner != 0 {
		query.Where(userupgradepack.HasUserPackageWith(userpackage.UserIDEQ(uint64(owner))))
	}
	if packageID != 0 {
		query.Where(userupgradepack.UserPackageIDEQ(packageID))
	}
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(userupgradepack.ByPurchasedAt(sql.OrderDesc()), userupgradepack.ByID(sql.OrderDesc()))
	}
	repo := crud.NewRepository[ent.UserUpgradePackQuery, ent.UserUpgradePackSelect, ent.UserUpgradePackCreate, ent.UserUpgradePackCreateBulk,
		ent.UserUpgradePackUpdate, ent.UserUpgradePackUpdateOne, ent.UserUpgradePackDelete, predicate.UserUpgradePack, pb.UserUpgradePack, ent.UserUpgradePack](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	if err != nil {
		return nil, 0, nil, err
	}
	rows, err := query.WithUserPackage().All(ctx)
	if err != nil {
		return nil, 0, nil, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	return rows, uint64(total), mask, err
}

func (r *PackageEntitlementsRepo) ListSoldUpgradePacks(ctx context.Context, req *paging.PagingRequest) (*pb.ListUserUpgradePacksResponse, error) {
	rows, total, mask, err := r.readSoldUpgradePacks(ctx, req, 0, 0)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.UserUpgradePack, 0, len(rows))
	for _, row := range rows {
		pkg, err := row.Edges.UserPackageOrErr()
		if err != nil {
			return nil, err
		}
		item := &pb.UserUpgradePack{
			Id: row.ID, UserId: row.UserID, UserPackageId: row.UserPackageID,
			UpgradePackId: row.UpgradePackID, OrderId: row.OrderID, Name: row.Name,
			Type: upgradePackType(string(row.Type)), Quantity: row.Quantity,
			PurchasedAt: timestamppb.New(row.PurchasedAt), ExpiresAt: timestamppb.New(pkg.ExpiresAt),
		}
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListUserUpgradePacksResponse{Items: items, Total: total}, nil
}

// ListOwnedUpgradePacks scopes persisted entitlements to the verified customer.
// M5-09 maps these internal rows to its own customer DTO and applies the validated field mask.
func (r *PackageEntitlementsRepo) ListOwnedUpgradePacks(ctx context.Context, owner uint32, req *paging.PagingRequest) ([]*ent.UserUpgradePack, uint64, *fieldmaskpb.FieldMask, error) {
	if owner == 0 {
		return nil, 0, nil, entitlementNotFound()
	}
	return r.readSoldUpgradePacks(ctx, req, owner, 0)
}

func (r *PackageEntitlementsRepo) readSoldTrafficPacks(ctx context.Context, req *paging.PagingRequest, owner uint32, packageID uint64) ([]*ent.UserTrafficPack, uint64, *fieldmaskpb.FieldMask, error) {
	fields := []string{"id", "name", "user_package_id", "traffic_pack_id", "order_id", "purchased_at", "expires_at"}
	projection := []string{"id", "name", "user_package_id", "traffic_pack_id", "order_id", "purchased_at", "traffic_bytes", "remaining_bytes", "expires_at"}
	if owner == 0 {
		fields = append(fields, "user_id")
		projection = append(projection, "user_id")
	}
	if packageID != 0 {
		projection = []string{"id", "name", "order_id", "purchased_at", "traffic_bytes", "remaining_bytes", "expires_at"}
	}
	q, err := prepareEntitlementList(req, fields, projection, owner)
	if err != nil {
		return nil, 0, nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.UserTrafficPack.Query()
	if owner != 0 {
		query.Where(usertrafficpack.HasUserPackageWith(userpackage.UserIDEQ(uint64(owner))))
	}
	if packageID != 0 {
		query.Where(usertrafficpack.UserPackageIDEQ(packageID))
	}
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(usertrafficpack.ByPurchasedAt(sql.OrderDesc()), usertrafficpack.ByID(sql.OrderDesc()))
	}
	repo := crud.NewRepository[ent.UserTrafficPackQuery, ent.UserTrafficPackSelect, ent.UserTrafficPackCreate, ent.UserTrafficPackCreateBulk,
		ent.UserTrafficPackUpdate, ent.UserTrafficPackUpdateOne, ent.UserTrafficPackDelete, predicate.UserTrafficPack, pb.UserTrafficPack, ent.UserTrafficPack](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	if err != nil {
		return nil, 0, nil, err
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, 0, nil, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	return rows, uint64(total), mask, err
}

func (r *PackageEntitlementsRepo) ListSoldTrafficPacks(ctx context.Context, req *paging.PagingRequest) (*pb.ListUserTrafficPacksResponse, error) {
	rows, total, mask, err := r.readSoldTrafficPacks(ctx, req, 0, 0)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.UserTrafficPack, 0, len(rows))
	for _, row := range rows {
		item := &pb.UserTrafficPack{
			Id: row.ID, UserId: row.UserID, UserPackageId: row.UserPackageID,
			TrafficPackId: row.TrafficPackID, OrderId: row.OrderID, Name: row.Name,
			TrafficBytes: row.TrafficBytes, RemainingBytes: row.RemainingBytes,
			PurchasedAt: timestamppb.New(row.PurchasedAt), ExpiresAt: timestamppb.New(row.ExpiresAt),
		}
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListUserTrafficPacksResponse{Items: items, Total: total}, nil
}

// ListOwnedTrafficPacks scopes persisted entitlements to the verified customer.
// M5-09 maps these internal rows to its own customer DTO and applies the validated field mask.
func (r *PackageEntitlementsRepo) ListOwnedTrafficPacks(ctx context.Context, owner uint32, req *paging.PagingRequest) ([]*ent.UserTrafficPack, uint64, *fieldmaskpb.FieldMask, error) {
	if owner == 0 {
		return nil, 0, nil, entitlementNotFound()
	}
	return r.readSoldTrafficPacks(ctx, req, owner, 0)
}
