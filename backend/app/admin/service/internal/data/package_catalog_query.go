package data

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packagegroup"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/packageplanassignment"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var packageIDFields = map[string]int{
	"id": 63, "group_id": 63, "area_id": 63, "line_group_id": 63,
	"root_domain_id": 63, "plan_id": 63, "user_id": 32, "sort": 32,
}

var packageOfferProjection = []string{
	"id", "name", "description", "group_id", "group_name", "traffic_quota_bytes",
	"bandwidth_limit_bps", "connection_limit", "domain_limit", "root_domain_limit",
	"nonstd_port_limit", "stream_port_limit", "cert_limit", "custom_cc_allowed",
	"websocket", "http3", "waf", "l2", "price_month", "price_quarter", "price_year",
}

func preparePackageList(req *paging.PagingRequest, fields, projection []string) (*paging.PagingRequest, error) {
	return listquery.Prepare(req, listquery.Policy{
		FilterFields: fields, SortFields: fields, ProjectFields: projection, UnsignedFields: packageIDFields,
	}, listquery.Scope{Portal: "admin"})
}

func packageDefaultOrder(q *paging.PagingRequest) bool {
	return q.GetOrderBy() == "" && len(q.GetSorting()) == 0
}

func (r *PackageRepo) ListGroups(ctx context.Context, req *paging.PagingRequest) (*pb.ListPackageGroupsResponse, error) {
	q, err := preparePackageList(req, []string{"id", "name", "sort", "visible"}, packagegroup.Columns)
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.PackageGroup.Query()
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(packagegroup.BySort(), packagegroup.ByID())
	}
	repo := crud.NewRepository[ent.PackageGroupQuery, ent.PackageGroupSelect, ent.PackageGroupCreate, ent.PackageGroupCreateBulk,
		ent.PackageGroupUpdate, ent.PackageGroupUpdateOne, ent.PackageGroupDelete, predicate.PackageGroup, pb.PackageGroup, ent.PackageGroup](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	if err != nil {
		return nil, err
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.PackageGroup, 0, len(rows))
	for _, row := range rows {
		item := packageGroupDTO(row)
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListPackageGroupsResponse{Items: items, Total: uint64(total)}, nil
}

func readPackagePlans(ctx context.Context, query *ent.PackagePlanQuery, req *paging.PagingRequest) ([]*ent.PackagePlan, uint64, error) {
	counter := query.Clone()
	repo := crud.NewRepository[ent.PackagePlanQuery, ent.PackagePlanSelect, ent.PackagePlanCreate, ent.PackagePlanCreateBulk,
		ent.PackagePlanUpdate, ent.PackagePlanUpdateOne, ent.PackagePlanDelete, predicate.PackagePlan, pb.PackagePlan, ent.PackagePlan](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, req)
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

func (r *PackageRepo) ListPlans(ctx context.Context, req *paging.PagingRequest) (*pb.ListPackagePlansResponse, error) {
	q, err := preparePackageList(req, []string{"id", "name", "group_id", "area_id", "line_group_id", "root_domain_id", "enabled", "sale_scope", "sort"}, packageplan.Columns)
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.PackagePlan.Query()
	if packageDefaultOrder(q) {
		query.Order(packageplan.BySort(), packageplan.ByID())
	}
	rows, total, err := readPackagePlans(ctx, query, q)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.PackagePlan, 0, len(rows))
	for _, row := range rows {
		item := packagePlanDTO(row)
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListPackagePlansResponse{Items: items, Total: total}, nil
}

func (r *PackageRepo) ListAssignments(ctx context.Context, req *paging.PagingRequest) (*pb.ListPackagePlanAssignmentsResponse, error) {
	q, err := preparePackageList(req, []string{"id", "plan_id", "user_id"}, packageplanassignment.Columns)
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.nodes.client.PackagePlanAssignment.Query()
	counter := query.Clone()
	if packageDefaultOrder(q) {
		query.Order(packageplanassignment.ByUserID(), packageplanassignment.ByID())
	}
	repo := crud.NewRepository[ent.PackagePlanAssignmentQuery, ent.PackagePlanAssignmentSelect, ent.PackagePlanAssignmentCreate,
		ent.PackagePlanAssignmentCreateBulk, ent.PackagePlanAssignmentUpdate, ent.PackagePlanAssignmentUpdateOne,
		ent.PackagePlanAssignmentDelete, predicate.PackagePlanAssignment, pb.PackagePlanAssignment, ent.PackagePlanAssignment](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, q)
	if err != nil {
		return nil, err
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.PackagePlanAssignment, 0, len(rows))
	for _, row := range rows {
		item := &pb.PackagePlanAssignment{
			Id: row.ID, PlanId: row.PlanID, UserId: row.UserID, CreatedAt: timestamppb.New(row.CreatedAt),
		}
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListPackagePlanAssignmentsResponse{Items: items, Total: uint64(total)}, nil
}

func packageOfferDTO(row *ent.PackagePlan) (*pb.PackageOffer, error) {
	group, err := row.Edges.GroupOrErr()
	if err != nil {
		return nil, err
	}
	return &pb.PackageOffer{
		Id: row.ID, Name: row.Name, Description: row.Description,
		GroupId: group.ID, GroupName: group.Name,
		TrafficQuotaBytes: row.TrafficQuotaBytes,
		BandwidthLimitBps: row.BandwidthLimitBps,
		ConnectionLimit:   row.ConnectionLimit,
		DomainLimit:       row.DomainLimit,
		RootDomainLimit:   row.RootDomainLimit,
		NonstdPortLimit:   row.NonstdPortLimit,
		StreamPortLimit:   row.StreamPortLimit,
		CertLimit:         row.CertLimit,
		CustomCcAllowed:   row.CustomCcAllowed,
		Websocket:         row.Websocket,
		Http3:             row.Http3,
		Waf:               row.Waf,
		L2:                row.L2,
		PriceMonth:        optionalPackagePrice(row.PriceMonth), PriceQuarter: optionalPackagePrice(row.PriceQuarter), PriceYear: optionalPackagePrice(row.PriceYear),
	}, nil
}

// availablePackages applies R-PKG-04 to list and detail using the verified customer identity.
func (r *PackageRepo) availablePackages(customer uint32) *ent.PackagePlanQuery {
	return availablePackagePlans(r.nodes.client, customer)
}

func availablePackagePlans(c *ent.Client, customer uint32) *ent.PackagePlanQuery {
	return c.PackagePlan.Query().Where(
		packageplan.EnabledEQ(true),
		packageplan.HasGroupWith(packagegroup.VisibleEQ(true)),
		packageplan.Or(
			packageplan.SaleScopeEQ(packageplan.SaleScopePUBLIC),
			packageplan.And(packageplan.SaleScopeEQ(packageplan.SaleScopeASSIGNED),
				packageplan.HasAssignmentsWith(packageplanassignment.UserIDEQ(uint64(customer)))),
		),
	)
}

func (r *PackageRepo) ListOffers(ctx context.Context, customer uint32, req *paging.PagingRequest) (*pb.ListPackageOffersResponse, error) {
	// The catalog combines shared offers and caller grants. The typed predicate
	// applies ownership; generic user_id filters refer to owned resource tables.
	if customer == 0 || req == nil || req.GetNoPaging() || req.Offset != nil || req.Limit != nil || req.Token != nil {
		return nil, biz.PackageCatalogError("INVALID_REQUEST")
	}
	q, err := preparePackageList(req, []string{"id", "group_id", "name", "sort"}, packageOfferProjection)
	if err != nil {
		return nil, err
	}
	// Project the mapped DTO so eager loading keeps the IDs needed for group_name.
	mask := q.FieldMask
	q.FieldMask = nil
	query := r.availablePackages(customer).WithGroup()
	if packageDefaultOrder(q) {
		query.Order(packageplan.ByGroupField(packagegroup.FieldSort), packageplan.ByGroupID(), packageplan.BySort(), packageplan.ByID())
	}
	rows, total, err := readPackagePlans(ctx, query, q)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.PackageOffer, 0, len(rows))
	for _, row := range rows {
		item, err := packageOfferDTO(row)
		if err != nil {
			return nil, err
		}
		applyDTOFieldMask(item, mask)
		items = append(items, item)
	}
	return &pb.ListPackageOffersResponse{Items: items, Total: total}, nil
}

func (r *PackageRepo) GetOffer(ctx context.Context, customer uint32, id uint64) (*pb.PackageOffer, error) {
	if customer == 0 || !biz.ValidNodeID(id) {
		return nil, biz.PackageCatalogError("NOT_FOUND")
	}
	row, err := r.availablePackages(customer).Where(packageplan.IDEQ(id)).WithGroup().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.PackageCatalogError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	return packageOfferDTO(row)
}
