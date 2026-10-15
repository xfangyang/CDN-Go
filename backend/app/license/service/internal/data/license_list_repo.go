package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/license"
	"cdn-go/app/license/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
	"strings"
)

func (r *AdminRepo) ListLicense(ctx context.Context, req *paging.PagingRequest) (*pb.ListLicenseResponse, error) {
	policy := listquery.Policy{FilterFields: []string{"id", "customer_id", "status", "created_at"}, SortFields: []string{"id", "customer_id", "status", "created_at"}, ProjectFields: []string{"id", "customer_id", "status", "created_at"}, UnsignedFields: map[string]int{"id": 64, "license_id": 64, "customer_id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.License, ent.License]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(requiredTimeConverter())
	m.AppendConverters(mapper.NewEnumTypeConverter[pb.LicenseStatus, license.Status](map[int32]string{0: "UNSPECIFIED", 1: "ACTIVE", 2: "SUSPENDED", 3: "REVOKED"}, map[string]int32{"UNSPECIFIED": 0, "ACTIVE": 1, "SUSPENDED": 2, "REVOKED": 3}).NewConverterPair())
	repo := crud.NewRepository[ent.LicenseQuery, ent.LicenseSelect, ent.LicenseCreate, ent.LicenseCreateBulk, ent.LicenseUpdate, ent.LicenseUpdateOne, ent.LicenseDelete, predicate.License, pb.License, ent.License](m)
	m.AppendConverters(mapper.NewGenericTypeConverterPair(license.Status(""), pb.LicenseStatus(0), func(s license.Status) pb.LicenseStatus {
		return pb.LicenseStatus(pb.LicenseStatus_value["LICENSE_STATUS_"+string(s)])
	}, func(s pb.LicenseStatus) license.Status {
		return license.Status(strings.TrimPrefix(s.String(), "LICENSE_STATUS_"))
	}))
	if err = normalizeLicenseStatus(checked.GetFilterExpr()); err != nil {
		return nil, err
	}
	q := r.data.Client.License.Query()
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	for _, item := range ret.Items {
		if err = fillBinding(ctx, r.data.Client, item); err != nil {
			return nil, err
		}
	}
	return &pb.ListLicenseResponse{Items: ret.Items, Total: ret.Total}, nil
}

func normalizeLicenseStatus(expr *paging.FilterExpr) error {
	if expr == nil {
		return nil
	}
	for _, condition := range expr.Conditions {
		if condition.Field != "status" {
			continue
		}
		normalize := func(v string) (string, error) {
			number, ok := pb.LicenseStatus_value[v]
			if !ok || number == 0 {
				return "", biz.AdminError("INVALID_REQUEST")
			}
			return strings.TrimPrefix(v, "LICENSE_STATUS_"), nil
		}
		for i, v := range condition.Values {
			value, err := normalize(v)
			if err != nil {
				return err
			}
			condition.Values[i] = value
		}
		if value, ok := condition.ValueOneof.(*paging.FilterCondition_Value); ok {
			var err error
			value.Value, err = normalize(value.Value)
			if err != nil {
				return err
			}
		}
	}
	for _, group := range expr.Groups {
		if err := normalizeLicenseStatus(group); err != nil {
			return err
		}
	}
	return nil
}
