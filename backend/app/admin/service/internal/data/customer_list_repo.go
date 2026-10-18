package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/user"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	entFilter "github.com/tx7do/go-crud/entgo/filter"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
	"google.golang.org/protobuf/types/known/timestamppb"
	"time"
)

func (r *CustomerRepo) ListCustomers(ctx context.Context, req *paging.PagingRequest) (*pb.ListCustomersResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "user_id", "username", "nickname", "email", "mobile", "user_group_id", "status", "created_at"}, SortFields: []string{"id", "user_id", "user_group_id", "status", "created_at", "updated_at"}, UnsignedFields: map[string]int{"id": 64, "user_id": 64, "user_group_id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	err = rewriteListConditions(checked.GetFilterExpr(), func(c *paging.FilterCondition) error {
		switch c.Field {
		case "username", "nickname", "email", "mobile":
			selectors, e := entFilter.NewStructuredFilter().BuildSelectors(&paging.FilterExpr{Type: paging.ExprType_AND, Conditions: []*paging.FilterCondition{c}})
			if e != nil {
				return e
			}
			ids, e := r.client.User.Query().Where(user.TenantIDEQ(0), user.UserTypeEQ("CUSTOMER")).Modify(selectors...).IDs(appViewer.NewSystemViewerContext(ctx))
			if e != nil {
				return e
			}
			idSetCondition(c, "user_id", ids)
		case "status":
			convert := func(v string) (string, error) {
				switch v {
				case "CUSTOMER_STATUS_ACTIVE":
					return "ACTIVE", nil
				case "CUSTOMER_STATUS_DISABLED":
					return "DISABLED", nil
				default:
					return "", biz.CustomerError("INVALID_STATUS")
				}
			}
			if len(c.Values) > 0 {
				for i, v := range c.Values {
					var e error
					c.Values[i], e = convert(v)
					if e != nil {
						return e
					}
				}
			} else {
				v, e := convert(c.GetValue())
				if e != nil {
					return e
				}
				c.ValueOneof = &paging.FilterCondition_Value{Value: v}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.Customer, ent.CustomerProfile]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(copierutil.NewTimeStringConverterPair())
	repo := crud.NewRepository[ent.CustomerProfileQuery, ent.CustomerProfileSelect, ent.CustomerProfileCreate, ent.CustomerProfileCreateBulk, ent.CustomerProfileUpdate, ent.CustomerProfileUpdateOne, ent.CustomerProfileDelete, predicate.CustomerProfile, pb.Customer, ent.CustomerProfile](m)
	q := r.client.CustomerProfile.Query()
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(ret.Items))
	for _, p := range ret.Items {
		ids = append(ids, p.Id)
	}
	rows, err := r.client.CustomerProfile.Query().Where(customerprofile.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[uint64]*ent.CustomerProfile{}
	userIDs := make([]uint32, 0, len(rows))
	for _, p := range rows {
		byID[p.ID] = p
		userIDs = append(userIDs, uint32(p.UserID))
	}
	users, err := r.client.User.Query().Where(user.IDIn(userIDs...), user.TenantIDEQ(0), user.UserTypeEQ("CUSTOMER")).All(appViewer.NewSystemViewerContext(ctx))
	if err != nil {
		return nil, err
	}
	byUser := map[uint32]*ent.User{}
	for _, u := range users {
		byUser[u.ID] = u
	}
	result := &pb.ListCustomersResponse{Total: ret.Total, Items: []*pb.Customer{}}
	for _, id := range ids {
		p := byID[id]
		if p == nil || byUser[uint32(p.UserID)] == nil {
			return nil, biz.CustomerError("NOT_FOUND")
		}
		result.Items = append(result.Items, customerDTO(p, byUser[uint32(p.UserID)]))
	}
	return result, nil
}
func (r *CustomerRepo) ListGroups(ctx context.Context, req *paging.PagingRequest) (*pb.ListUserGroupsResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "name", "is_default", "created_at"}, SortFields: []string{"id", "name", "is_default", "created_at"}, UnsignedFields: map[string]int{"id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.UserGroup, ent.UserGroup]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(copierutil.NewTimeStringConverterPair())
	// New business timestamps are time.Time values, unlike nullable GoWind timestamps.
	m.AppendConverters(copierutil.NewGenericTypeConverterPair(time.Time{}, &timestamppb.Timestamp{},
		func(value time.Time) *timestamppb.Timestamp { return timestamppb.New(value) },
		func(value *timestamppb.Timestamp) time.Time { return value.AsTime() }))
	repo := crud.NewRepository[ent.UserGroupQuery, ent.UserGroupSelect, ent.UserGroupCreate, ent.UserGroupCreateBulk, ent.UserGroupUpdate, ent.UserGroupUpdateOne, ent.UserGroupDelete, predicate.UserGroup, pb.UserGroup, ent.UserGroup](m)
	q := r.client.UserGroup.Query()
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	return &pb.ListUserGroupsResponse{Items: ret.Items, Total: ret.Total}, nil
}
