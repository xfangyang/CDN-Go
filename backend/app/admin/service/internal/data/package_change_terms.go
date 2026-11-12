package data

import (
	"context"
	"encoding/json"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/order"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/userpackageterm"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

type packageChangeOrderSnapshot struct {
	packagePurchaseSnapshot
	FromPlanID uint64                  `json:"fromPlanId,string,omitempty"`
	Change     *biz.PackageChangeQuote `json:"change,omitempty"`
}

func invalidPackageChangeTerm() *kerrors.Error {
	return kerrors.InternalServer("PACKAGE_CHANGE_INVALID_TERM", "无法核验套餐计费期或关联订单")
}

// Use the original immutable order rather than inferring a nominal period
// from elapsed days. U-084：手动赠期无名义周期，CHANGE 保留选定周期。
func packageChangeTermFromOrder(pkg *ent.UserPackage, term *ent.UserPackageTerm) (biz.PackageChangeTerm, error) {
	out := biz.PackageChangeTerm{ID: term.ID, StartsAt: term.StartsAt, EndsAt: term.EndsAt, ClosedAt: term.ClosedAt, Amount: term.Amount}
	row := term.Edges.Order
	if term.UserPackageID != pkg.ID || row == nil || row.ID != term.OrderID || row.UserID != pkg.UserID || row.Status != order.StatusPAID {
		return out, invalidPackageChangeTerm()
	}
	var snapshot packageChangeOrderSnapshot
	if err := json.Unmarshal(row.SnapshotJSON, &snapshot); err != nil {
		return out, invalidPackageChangeTerm().WithCause(err)
	}
	if snapshot.UserPackageID != pkg.ID || !snapshot.StartsAt.Equal(term.StartsAt) || !snapshot.EndsAt.Equal(term.EndsAt) {
		return out, invalidPackageChangeTerm()
	}
	switch term.Source {
	case userpackageterm.SourceNEW:
		if row.Type != order.TypePACKAGE_NEW || snapshot.Action != string(row.Type) {
			return out, invalidPackageChangeTerm()
		}
	case userpackageterm.SourceRENEW:
		if row.Type != order.TypePACKAGE_RENEW || snapshot.Action != string(row.Type) {
			return out, invalidPackageChangeTerm()
		}
	case userpackageterm.SourceADMIN:
		if row.Type != order.TypeADMIN_ASSIGN || !term.Amount.Decimal().IsZero() {
			return out, invalidPackageChangeTerm()
		}
		if snapshot.Action == "ADMIN_EXTEND" {
			if snapshot.Days == 0 || snapshot.Period != "" || !row.PayableAmount.Decimal().IsZero() {
				return out, invalidPackageChangeTerm()
			}
			return out, nil
		}
		if snapshot.Action != "ADMIN_ASSIGN" {
			return out, invalidPackageChangeTerm()
		}
	case userpackageterm.SourceCHANGE:
		if row.Type != order.TypePACKAGE_CHANGE || snapshot.Action != string(row.Type) || snapshot.Change == nil {
			return out, invalidPackageChangeTerm()
		}
	default:
		return out, invalidPackageChangeTerm()
	}
	period := pb.PackageBillingPeriod(pb.PackageBillingPeriod_value["PACKAGE_BILLING_PERIOD_"+snapshot.Period])
	if !validPurchasePeriod(period) {
		return out, invalidPackageChangeTerm()
	}
	if term.Source == userpackageterm.SourceCHANGE {
		if snapshot.Change.Period != period || !snapshot.Change.CalculatedAt.Equal(term.StartsAt) ||
			!snapshot.Change.ExpiresAt.Equal(term.EndsAt) || !snapshot.Change.TermAmount.Decimal().Equal(term.Amount.Decimal()) ||
			!snapshot.Change.ChargedAmount.Decimal().Equal(row.PayableAmount.Decimal()) {
			return out, invalidPackageChangeTerm()
		}
	} else if !row.PayableAmount.Decimal().Equal(term.Amount.Decimal()) {
		return out, invalidPackageChangeTerm()
	}
	out.Period = period
	return out, nil
}

func loadPackageChangeTerms(ctx context.Context, client *ent.Client, pkg *ent.UserPackage, now time.Time) ([]biz.PackageChangeTerm, error) {
	rows, err := client.UserPackageTerm.Query().Where(userpackageterm.UserPackageIDEQ(pkg.ID),
		userpackageterm.ClosedAtIsNil(), userpackageterm.EndsAtGT(now)).WithOrder().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, invalidPackageChangeTerm()
	}
	terms := make([]biz.PackageChangeTerm, 0, len(rows))
	for _, row := range rows {
		term, err := packageChangeTermFromOrder(pkg, row)
		if err != nil {
			return nil, err
		}
		terms = append(terms, term)
	}
	return terms, nil
}

func validPackageChangePage(offset, limit int) bool {
	return offset >= 0 && limit >= 1 && limit <= 100
}

func (r *PackageChangeRepo) Terms(ctx context.Context, actor PackageChangeActor, packageID uint64, offset, limit int) ([]*ent.UserPackageTerm, uint64, error) {
	if !validPackageChangePage(offset, limit) {
		return nil, 0, packageChangeInvalid()
	}
	var result []*ent.UserPackageTerm
	var count int
	err := r.read(ctx, func(ctx context.Context, client *ent.Client) error {
		pkg, err := scopedChangePackage(ctx, client, actor, packageID)
		if err != nil {
			return err
		}
		query := client.UserPackageTerm.Query().Where(userpackageterm.UserPackageIDEQ(pkg.ID))
		count, err = query.Clone().Count(ctx)
		if err != nil {
			return err
		}
		result, err = query.Order(userpackageterm.ByStartsAt(), userpackageterm.ByID()).Offset(offset).Limit(limit).All(ctx)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	return result, uint64(count), nil
}

func (r *PackageChangeRepo) Changes(ctx context.Context, actor PackageChangeActor, packageID uint64, offset, limit int) ([]*ent.PackageChange, uint64, error) {
	if !validPackageChangePage(offset, limit) {
		return nil, 0, packageChangeInvalid()
	}
	var result []*ent.PackageChange
	var count int
	err := r.read(ctx, func(ctx context.Context, client *ent.Client) error {
		pkg, err := scopedChangePackage(ctx, client, actor, packageID)
		if err != nil {
			return err
		}
		query := client.PackageChange.Query().Where(packagechange.UserPackageIDEQ(pkg.ID), packagechange.UserIDEQ(pkg.UserID))
		count, err = query.Clone().Count(ctx)
		if err != nil {
			return err
		}
		result, err = query.Order(ent.Desc(packagechange.FieldID)).Offset(offset).Limit(limit).All(ctx)
		for _, row := range result {
			row.Edges.UserPackage = pkg
		}
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	return result, uint64(count), nil
}
