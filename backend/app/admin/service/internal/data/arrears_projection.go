package data

import (
	"context"
	"math"
	"slices"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/receivable"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"

	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
)

const packageArrearsReason = "ARREARS"

type ArrearsProjection struct {
	nodes    *NodeRepo
	packages *UserPackageRepo
}

func NewArrearsProjection(nodes *NodeRepo, packages *UserPackageRepo) *ArrearsProjection {
	return &ArrearsProjection{nodes: nodes, packages: packages}
}

// ApplyUserTx projects a user's current debt after a receivable mutation. The
// caller holds the license and inventory fences for the entire transaction.
// R-FIN-07：登记或结清后，在同一事务复核该用户所有未结清应收。
func (r *ArrearsProjection) ApplyUserTx(ctx context.Context, tx *ent.Tx, userID uint64) error {
	if userID == 0 || userID > math.MaxUint32 {
		return pb.ErrorFinanceErrorReasonInvalidRequest("欠费用户无效")
	}
	enabled, err := readArrearsStopEnabled(ctx, tx.Client())
	if err != nil {
		return err
	}
	return r.applyTx(ctx, tx, enabled, userID)
}

// ApplySettingTx projects the setting value saved in the caller's licensed
// inventory transaction. / U-079：使用同事务写入的欠费开关值。
func (r *ArrearsProjection) ApplySettingTx(ctx context.Context, tx *ent.Tx, enabled bool) error {
	return r.applyTx(ctx, tx, enabled, 0)
}

// SweepArrears checks elapsed grace periods through the normal inventory and
// license transaction. / R-FIN-07：周期检查在许可和库存事务内投影欠费原因。
func (r *ArrearsProjection) SweepArrears(ctx context.Context) error {
	return r.nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		enabled, err := readArrearsStopEnabled(ctx, tx.Client())
		if err != nil {
			return err
		}
		return r.ApplySettingTx(ctx, tx, enabled)
	})
}

func readArrearsStopEnabled(ctx context.Context, client *ent.Client) (bool, error) {
	row, err := client.CDNSetting.Query().Where(cdnsetting.SectionEQ("misc"), cdnsetting.KeyEQ("default")).Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	value, exists := row.ValueJSON["arrearsStopEnabled"]
	if !exists {
		return false, nil
	}
	enabled, ok := value.(bool)
	if !ok {
		return false, biz.CustomerError("INVALID_SETTING_VALUE")
	}
	return enabled, nil
}

func receivableGraceCutoff(now time.Time) time.Time {
	return now.UTC().Add(-biz.ReceivableGracePeriod).Truncate(time.Microsecond)
}

// A newly assigned or purchased package joins the user's already-effective
// arrears state in the same inventory transaction as the new sold row.
func userHasActiveArrears(ctx context.Context, client *ent.Client, userID uint64, now time.Time) (bool, error) {
	enabled, err := readArrearsStopEnabled(ctx, client)
	if err != nil || !enabled {
		return false, err
	}
	return client.Receivable.Query().Where(receivable.UserIDEQ(userID), receivable.SettledAtIsNil(),
		receivable.DueAtLTE(receivableGraceCutoff(now))).Exist(ctx)
}

func (r *ArrearsProjection) applyTx(ctx context.Context, tx *ent.Tx, enabled bool, userID uint64) error {
	query := tx.UserPackage.Query().Where(userpackage.StatusNEQ(userpackage.StatusDELETED))
	if userID != 0 {
		query.Where(userpackage.UserIDEQ(userID))
	}
	marked := func(s *entsql.Selector) {
		s.Where(sqljson.ValueContains(s.C(userpackage.FieldDisableReasons), packageArrearsReason))
	}
	if enabled {
		cutoff := receivableGraceCutoff(r.nodes.Now())
		overdue := func(s *entsql.Selector) {
			debts := entsql.Table(receivable.Table)
			dueUsers := entsql.Select(debts.C(receivable.FieldUserID)).From(debts).Where(entsql.And(
				entsql.IsNull(debts.C(receivable.FieldSettledAt)), entsql.LTE(debts.C(receivable.FieldDueAt), cutoff),
			))
			if userID != 0 {
				dueUsers.Where(entsql.EQ(debts.C(receivable.FieldUserID), userID))
			}
			s.Where(entsql.In(s.C(userpackage.FieldUserID), dueUsers))
		}
		// Only rows where the desired and stored states differ need a new revision.
		query.Where(userpackage.Or(
			userpackage.And(overdue, userpackage.Not(marked)),
			userpackage.And(userpackage.Not(overdue), marked),
		))
	} else {
		query.Where(marked)
	}
	rows, err := query.Order(userpackage.ByID()).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.Revision >= math.MaxInt64 {
			return biz.UserPackageError("CONFLICT_REVISION")
		}
		reasons := biz.PackageReasons(row.DisableReasons, packageArrearsReason, enabled && !slices.Contains(row.DisableReasons, packageArrearsReason))
		if err = tx.UserPackage.UpdateOne(row).SetDisableReasons(reasons).SetStatus(packageStatus(reasons)).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		if err = r.packages.recordConfig(ctx, tx, row, "PACKAGE_ARREARS"); err != nil {
			return err
		}
	}
	return nil
}
