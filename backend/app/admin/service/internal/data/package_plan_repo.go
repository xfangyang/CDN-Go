package data

import (
	"context"
	"math"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/packageplanassignment"
	"cdn-go/pkg/money"

	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func optionalPackagePrice(value *money.Amount) *string {
	if value == nil {
		return nil
	}
	return trans.Ptr(value.String())
}

func packagePlanDTO(row *ent.PackagePlan) *pb.PackagePlan {
	return &pb.PackagePlan{
		Id: row.ID, Name: &row.Name, Description: &row.Description,
		GroupId: &row.GroupID, AreaId: &row.AreaID, Enabled: &row.Enabled, Sort: &row.Sort,
		SaleScope:   trans.Ptr(pb.PackageSaleScope(pb.PackageSaleScope_value["PACKAGE_SALE_SCOPE_"+string(row.SaleScope)])),
		LineGroupId: &row.LineGroupID, BackupLineGroupId: row.BackupLineGroupID, RootDomainId: &row.RootDomainID,
		TrafficQuotaBytes: &row.TrafficQuotaBytes,
		BandwidthLimitBps: &row.BandwidthLimitBps,
		ConnectionLimit:   &row.ConnectionLimit,
		WebsiteLimit:      &row.WebsiteLimit,
		DomainLimit:       &row.DomainLimit,
		RootDomainLimit:   &row.RootDomainLimit,
		NonstdPortLimit:   &row.NonstdPortLimit,
		StreamPortLimit:   &row.StreamPortLimit,
		CertLimit:         &row.CertLimit,
		CustomCcAllowed:   &row.CustomCcAllowed,
		Websocket:         &row.Websocket,
		Http3:             &row.Http3,
		Waf:               &row.Waf,
		L2:                &row.L2,
		PriceMonth:        optionalPackagePrice(row.PriceMonth), PriceQuarter: optionalPackagePrice(row.PriceQuarter), PriceYear: optionalPackagePrice(row.PriceYear),
		Revision: row.Revision, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func packagePlanRow(ctx context.Context, c *ent.Client, id uint64) (*ent.PackagePlan, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.PackageCatalogError("NOT_FOUND")
	}
	row, err := c.PackagePlan.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, biz.PackageCatalogError("NOT_FOUND")
	}
	return row, err
}

func (r *PackageRepo) GetPlan(ctx context.Context, id uint64) (*pb.PackagePlan, error) {
	row, err := packagePlanRow(ctx, r.nodes.client, id)
	if err != nil {
		return nil, err
	}
	return packagePlanDTO(row), nil
}

func packagePlanWritable(p *pb.PackagePlan) bool {
	return p != nil && p.Id == 0 && p.Revision == 0 && p.CreatedAt == nil && p.UpdatedAt == nil
}

func (r *PackageRepo) validatePlanBindings(ctx context.Context, c *ent.Client, p *pb.PackagePlan) error {
	return r.checkPlanBindings(ctx, c, p, true)
}

// U-089: changes that introduce no new delivery target retain the local
// checks and can proceed during a DNS provider read outage.
func (r *PackageRepo) checkPlanBindings(ctx context.Context, c *ent.Client, p *pb.PackagePlan, verifyProvider bool) error {
	if _, err := c.PackageGroup.Get(ctx, p.GetGroupId()); err != nil {
		if ent.IsNotFound(err) {
			return biz.PackageCatalogError("INVALID_GROUP")
		}
		return err
	}
	if _, err := c.Area.Get(ctx, p.GetAreaId()); err != nil {
		if ent.IsNotFound(err) {
			return biz.PackageCatalogError("INVALID_AREA")
		}
		return err
	}
	root, err := c.RootDomain.Get(ctx, p.GetRootDomainId())
	if ent.IsNotFound(err) {
		return biz.PackageCatalogError("INVALID_ROOT")
	}
	if err != nil {
		return err
	}
	if !root.Enabled {
		return biz.PackageCatalogError("INVALID_ROOT")
	}
	account, err := c.DNSAccount.Get(ctx, root.DNSAccountID)
	if ent.IsNotFound(err) {
		return biz.PackageCatalogError("INVALID_ROOT")
	}
	if err != nil {
		return err
	}
	if !account.Enabled {
		return biz.PackageCatalogError("INVALID_ROOT")
	}
	for _, id := range unionDNSIDs([]uint64{p.GetLineGroupId()}, []uint64{p.GetBackupLineGroupId()}) {
		if id == 0 {
			continue
		}
		line, err := c.LineGroup.Get(ctx, id)
		if ent.IsNotFound(err) {
			return biz.PackageCatalogError("INVALID_LINE")
		}
		if err != nil {
			return err
		}
		lineArea, err := c.Area.Get(ctx, line.AreaID)
		if ent.IsNotFound(err) {
			return biz.PackageCatalogError("INVALID_LINE")
		}
		if err != nil {
			return err
		}
		if !lineArea.Enabled {
			return biz.PackageCatalogError("INVALID_LINE")
		}
		if verifyProvider {
			if err := r.lines.ValidateBindingTx(ctx, c, id, []uint64{root.ID}); err != nil {
				return err
			}
		}
	}
	return nil
}

func setPackagePlan(m *ent.PackagePlanMutation, p *pb.PackagePlan, prices biz.PackagePrices) {
	m.SetName(strings.TrimSpace(p.GetName()))
	m.SetDescription(p.GetDescription())
	m.SetGroupID(p.GetGroupId())
	m.SetAreaID(p.GetAreaId())
	m.SetSaleScope(packageplan.SaleScope(strings.TrimPrefix(p.GetSaleScope().String(), "PACKAGE_SALE_SCOPE_")))
	m.SetEnabled(p.GetEnabled())
	m.SetSort(p.GetSort())
	m.SetLineGroupID(p.GetLineGroupId())
	if p.GetBackupLineGroupId() == 0 {
		m.ClearBackupLineGroupID()
	} else {
		m.SetBackupLineGroupID(p.GetBackupLineGroupId())
	}
	m.SetRootDomainID(p.GetRootDomainId())
	m.SetTrafficQuotaBytes(p.GetTrafficQuotaBytes())
	m.SetBandwidthLimitBps(p.GetBandwidthLimitBps())
	m.SetConnectionLimit(p.GetConnectionLimit())
	m.SetWebsiteLimit(p.GetWebsiteLimit())
	m.SetDomainLimit(p.GetDomainLimit())
	m.SetRootDomainLimit(p.GetRootDomainLimit())
	m.SetNonstdPortLimit(p.GetNonstdPortLimit())
	m.SetStreamPortLimit(p.GetStreamPortLimit())
	m.SetCertLimit(p.GetCertLimit())
	m.SetCustomCcAllowed(p.GetCustomCcAllowed())
	m.SetWebsocket(p.GetWebsocket())
	m.SetHttp3(p.GetHttp3())
	m.SetWaf(p.GetWaf())
	m.SetL2(p.GetL2())
	if prices.Month == nil {
		m.ClearPriceMonth()
	} else {
		m.SetPriceMonth(*prices.Month)
	}
	if prices.Quarter == nil {
		m.ClearPriceQuarter()
	} else {
		m.SetPriceQuarter(*prices.Quarter)
	}
	if prices.Year == nil {
		m.ClearPriceYear()
	} else {
		m.SetPriceYear(*prices.Year)
	}
}

func (r *PackageRepo) CreatePlan(ctx context.Context, req *pb.CreatePackagePlanRequest) (result *pb.PackagePlan, err error) {
	d := req.GetData()
	if !packagePlanWritable(d) {
		return nil, biz.PackageCatalogError("INVALID_REQUEST")
	}
	prices, err := biz.ValidatePackagePlan(d)
	if err != nil {
		return nil, err
	}
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := r.validatePlanBindings(ctx, tx.Client(), d); e != nil {
			return e
		}
		create := tx.PackagePlan.Create()
		setPackagePlan(create.Mutation(), d, prices)
		row, e := create.Save(ctx)
		if e != nil {
			return e
		}
		result = packagePlanDTO(row)
		return nil
	})
	return result, err
}

func (r *PackageRepo) changePlan(ctx context.Context, id, revision uint64,
	change func(context.Context, *ent.Tx, *ent.PackagePlan) (*ent.PackagePlan, error),
) (result *pb.PackagePlan, err error) {
	err = r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := packagePlanRow(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if row.Revision != revision {
			return biz.PackageCatalogError("CONFLICT_REVISION")
		}
		next, e := change(ctx, tx, row)
		if e != nil {
			return e
		}
		result = packagePlanDTO(next)
		return nil
	})
	return result, err
}

func (r *PackageRepo) UpdatePlan(ctx context.Context, req *pb.UpdatePackagePlanRequest) (*pb.PackagePlan, error) {
	d := req.GetData()
	if !packagePlanWritable(d) || d.Enabled != nil {
		return nil, biz.PackageCatalogError("INVALID_REQUEST")
	}
	fields, err := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(),
		"name", "description", "group_id", "area_id", "sale_scope", "sort",
		"line_group_id", "backup_line_group_id", "root_domain_id", "traffic_quota_bytes",
		"bandwidth_limit_bps", "connection_limit", "website_limit", "domain_limit", "root_domain_limit",
		"nonstd_port_limit", "stream_port_limit", "cert_limit", "custom_cc_allowed",
		"websocket", "http3", "waf", "l2", "price_month", "price_quarter", "price_year")
	if err != nil {
		return nil, biz.PackageCatalogError("INVALID_REQUEST").WithCause(err)
	}
	return r.changePlan(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.PackagePlan) (*ent.PackagePlan, error) {
		p := packagePlanDTO(row)
		mergeNodeFields(p, d, fields)
		prices, err := biz.ValidatePackagePlan(p)
		if err != nil {
			return nil, err
		}
		if err := r.validatePlanBindings(ctx, tx.Client(), p); err != nil {
			return nil, err
		}
		update := tx.PackagePlan.UpdateOne(row).AddRevision(1)
		setPackagePlan(update.Mutation(), p, prices)
		return update.Save(ctx)
	})
}

func (r *PackageRepo) SetPlanEnabled(ctx context.Context, req *pb.ChangePackagePlanStatusRequest, enabled bool) (*pb.PackagePlan, error) {
	return r.changePlan(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.PackagePlan) (*ent.PackagePlan, error) {
		if enabled {
			if err := r.validatePlanBindings(ctx, tx.Client(), packagePlanDTO(row)); err != nil {
				return nil, err
			}
		}
		if row.Enabled == enabled {
			return row, nil
		}
		return tx.PackagePlan.UpdateOne(row).SetEnabled(enabled).AddRevision(1).Save(ctx)
	})
}

func (r *PackageRepo) SetAssignment(ctx context.Context, req *pb.ChangePackagePlanAssignmentRequest, grant bool) (*pb.PackagePlan, error) {
	uid := req.GetUserId()
	if uid == 0 || uid > math.MaxUint32 {
		return nil, biz.PackageCatalogError("INVALID_CUSTOMER")
	}
	return r.changePlan(ctx, req.GetId(), req.GetRevision(), func(ctx context.Context, tx *ent.Tx, row *ent.PackagePlan) (*ent.PackagePlan, error) {
		if grant {
			if row.SaleScope != packageplan.SaleScopeASSIGNED {
				return nil, biz.PackageCatalogError("ASSIGNED_ONLY")
			}
			customer, err := tx.CustomerProfile.Query().Where(customerprofile.UserIDEQ(uid)).Exist(ctx)
			if err != nil {
				return nil, err
			}
			if !customer {
				return nil, biz.PackageCatalogError("INVALID_CUSTOMER")
			}
		}
		membership := packageplanassignment.And(packageplanassignment.PlanIDEQ(row.ID), packageplanassignment.UserIDEQ(uid))
		if grant {
			exists, err := tx.PackagePlanAssignment.Query().Where(membership).Exist(ctx)
			if err != nil {
				return nil, err
			}
			if exists {
				return row, nil
			}
			if err := tx.PackagePlanAssignment.Create().SetPlanID(row.ID).SetUserID(uid).Exec(ctx); err != nil {
				return nil, err
			}
		} else {
			count, err := tx.PackagePlanAssignment.Delete().Where(membership).Exec(ctx)
			if err != nil {
				return nil, err
			}
			if count == 0 {
				return row, nil
			}
		}
		return tx.PackagePlan.UpdateOne(row).AddRevision(1).Save(ctx)
	})
}
