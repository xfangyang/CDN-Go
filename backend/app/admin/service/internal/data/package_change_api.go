package data

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const packageChangeAction = "package:change"

func UserPackageTermDTO(row *ent.UserPackageTerm) *pb.UserPackageTerm {
	value := &pb.UserPackageTerm{
		Id: row.ID, UserPackageId: row.UserPackageID, OrderId: row.OrderID,
		Source:   pb.UserPackageTermSource(pb.UserPackageTermSource_value["USER_PACKAGE_TERM_SOURCE_"+string(row.Source)]),
		StartsAt: timestamppb.New(row.StartsAt), EndsAt: timestamppb.New(row.EndsAt),
		Amount: row.Amount.String(),
	}
	if row.ClosedAt != nil {
		value.ClosedAt = timestamppb.New(*row.ClosedAt)
	}
	return value
}

// PackageChangeDTO exposes the same financial history to the owner and admin.
// Delivery and audit internals stay in their dedicated server-side records.
func PackageChangeDTO(row *ent.PackageChange) *pb.PackageChange {
	return &pb.PackageChange{
		Id: row.ID, OrderId: row.OrderID, FromPlanId: row.FromPlanID, ToPlanId: row.ToPlanID,
		Mode: string(row.Mode), Status: string(row.Status), Waived: row.Waived,
		RemainingValue: row.RemainingValue.Decimal().StringFixed(2), NewCost: row.NewCost.Decimal().StringFixed(2),
		ChargedAmount: row.ChargedAmount.Decimal().StringFixed(2), RefundedAmount: row.RefundedAmount.Decimal().StringFixed(2),
		CreatedAt: timestamppb.New(row.CreatedAt),
	}
}

// PackageChangeHistoryDTO adds operational details only to the administrator history.
func (r *PackageChangeRepo) PackageChangeHistoryDTO(row *ent.PackageChange, admin bool) *pb.PackageChange {
	value := PackageChangeDTO(row)
	if row.SwitchGeneration == 0 {
		return value
	}
	if pkg := row.Edges.UserPackage; pkg != nil && row.Status != packagechange.StatusCOMPLETED && row.Status != packagechange.StatusCANCELLED {
		value.Paused = !r.purchase.purchaseTime().Before(pkg.ExpiresAt)
	}
	if !admin {
		return value
	}
	state, err := readPackageSwitchState(row)
	if err != nil {
		return value
	}
	value.Phase = state.Phase
	value.TimedOut = state.TimedOut
	if !state.DrainUntil.IsZero() {
		value.DrainUntil = timestamppb.New(state.DrainUntil)
	}
	switch row.LastError {
	case "PACKAGE_SWITCH_FAILED":
		value.FailureCode = row.LastError
	case "PACKAGE_SWITCH_RETRY_DEADLINE", "PACKAGE_SWITCH_CLEANUP_RETRY_DEADLINE", "PACKAGE_SWITCH_TASK_CANCELLED":
		value.FailureCode = row.LastError
		value.Retryable = !value.Paused && (row.Status == packagechange.StatusFAILED ||
			row.Status == packagechange.StatusCANCELLED && row.CleanupPending)
	}
	return value
}

func packageChangeViolationsDTO(violations []biz.PackageChangeViolation) []*pb.PackageChangeViolation {
	values := make([]*pb.PackageChangeViolation, 0, len(violations))
	for _, violation := range violations {
		values = append(values, &pb.PackageChangeViolation{Code: violation.Resource, Used: violation.Used, Limit: violation.Limit})
	}
	return values
}

func PackageChangeQuoteDTO(preview *PackageChangePreview) *pb.PackageChangeQuote {
	quote := preview.Quote
	return &pb.PackageChangeQuote{
		Id: preview.UserPackageID, TargetPlanId: preview.TargetPlanID, Revision: preview.Revision, Mode: preview.Mode,
		RemainingValue: quote.RemainingValue.Decimal().StringFixed(2), NewCost: quote.NewCost.Decimal().StringFixed(2),
		Difference: quote.Difference.Decimal().StringFixed(2), TermAmount: quote.TermAmount.Decimal().StringFixed(2),
		ChargedAmount: quote.ChargedAmount.Decimal().StringFixed(2), RefundedAmount: quote.RefundedAmount.Decimal().StringFixed(2),
		Cycle: quote.Period, Waive: quote.Waived, Violations: packageChangeViolationsDTO(preview.Violations),
		Confirmation: preview.Confirmation,
	}
}

type packageChangeResponseError struct{ status *kerrors.Error }

func (e packageChangeResponseError) Error() string { return e.status.Message }
func (e packageChangeResponseError) Unwrap() error { return e.status }

func packageChangeApplyError(err error) error {
	var changed *PackageChangeQuoteChangedError
	if errors.As(err, &changed) {
		payload, encodeErr := protojson.Marshal(PackageChangeQuoteDTO(changed.Preview))
		if encodeErr != nil {
			return encodeErr
		}
		return packageChangeResponseError{status: kerrors.Conflict("PACKAGE_CHANGE_QUOTE_CHANGED", changed.Error()).
			WithMetadata(map[string]string{"quote": string(payload)})}
	}
	var blocked *PackageChangeResourceError
	if errors.As(err, &blocked) {
		type violationJSON struct {
			Code  string `json:"code"`
			Used  string `json:"used"`
			Limit uint32 `json:"limit"`
		}
		values := make([]violationJSON, 0, len(blocked.Violations))
		for _, violation := range blocked.Violations {
			values = append(values, violationJSON{Code: violation.Resource, Used: strconv.FormatUint(violation.Used, 10), Limit: violation.Limit})
		}
		payload, encodeErr := json.Marshal(values)
		if encodeErr != nil {
			return encodeErr
		}
		return packageChangeResponseError{status: kerrors.Conflict("PACKAGE_CHANGE_RESOURCES_UNSUPPORTED", blocked.Error()).
			WithMetadata(map[string]string{"violations": string(payload)})}
	}
	return err
}

// Apply settles and saves its idempotency response in one licensed transaction.
// R-FIN-08 and U-084.
func (r *PackageChangeRepo) Apply(ctx context.Context, actor PackageChangeActor, q *pb.ApplyPackageChangeRequest) (*pb.PackageChangeResult, error) {
	kind, err := actor.kind()
	if err != nil {
		return nil, err
	}
	req := PackageChangeRequest{
		UserPackageID: q.GetId(), TargetPlanID: q.GetTargetPlanId(), Revision: q.GetRevision(),
		Waive: q.GetWaive(), Confirmation: q.GetConfirmation(),
	}
	if err := validatePackageChangeRequest(actor, req, true); err != nil {
		return nil, err
	}
	normalized := &pb.ApplyPackageChangeRequest{
		Id: req.UserPackageID, TargetPlanId: req.TargetPlanID, Revision: req.Revision,
		Waive: req.Waive, Confirmation: req.Confirmation,
	}
	result, err := financeMutation(ctx, r.purchase.finance, actor.OperatorID, kind, packageChangeAction, normalized, &pb.PackageChangeResult{},
		func(ctx context.Context, tx *ent.Tx) error {
			return r.AuthorizeTx(ctx, tx, actor, req.UserPackageID)
		}, func(ctx context.Context, tx *ent.Tx) (*pb.PackageChangeResult, error) {
			value, err := r.ApplyTx(ctx, tx, actor, req)
			if err != nil {
				return nil, err
			}
			return &pb.PackageChangeResult{OrderId: value.Order.Id, Term: value.Term, Change: PackageChangeDTO(value.Change)}, nil
		})
	return result, packageChangeApplyError(err)
}
