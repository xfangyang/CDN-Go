package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"context"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"strings"
)

// R-FIN-03/14.4: the row lock, proof uniqueness, license grant, review and audit share one transaction.
// 审核、交易哈希唯一性、授权签发和审计同事务。
func (s *Orders) Review(ctx context.Context, actor uint64, key string, request *pb.ReviewOrderRequest) (*pb.Order, error) {
	if request == nil || request.Id == 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	r := proto.Clone(request).(*pb.ReviewOrderRequest)
	r.TransactionHash = strings.ToLower(strings.TrimSpace(r.TransactionHash))
	r.Reason = strings.TrimSpace(r.Reason)
	if r.Approve {
		amount, err := StoreAmount(r.AmountReceived)
		if err != nil {
			return nil, err
		}
		r.AmountReceived = amount.String()
	}
	var row *pb.Order
	return s.execute(ctx, actor, key, "order:review", r, func(tx OrderTx) error { var err error; row, err = tx.Order(ctx, r.Id, 0); return err }, func(tx OrderTx) (*pb.Order, error) {
		if row.Status == "APPROVED" && r.Approve {
			if r.TransactionHash != row.TransactionHash || r.AmountReceived != row.AmountReceived {
				return nil, AdminError("RESOURCE_CONFLICT")
			}
			return row, nil
		}
		amount, err := ReviewAmount(r, row)
		if err != nil {
			return nil, err
		}
		now := s.now().UTC().Truncate(1e9)
		if r.Approve {
			if row.Kind == "RENEWAL" {
				l, err := tx.License(ctx, row.LicenseId, row.CustomerId)
				if err != nil {
					return nil, err
				}
				if !MatchingEntitlements(l, int32(row.NodeLimit), row.Features) {
					return nil, AdminError("RESOURCE_CONFLICT")
				}
				if err = ApplyRenewal(l, row.DurationDays, now); err != nil {
					return nil, err
				}
				if err = tx.SaveRenewal(ctx, l); err != nil {
					return nil, err
				}
			} else {
				row.LicenseId, err = tx.Grant(ctx, row)
				if err != nil {
					return nil, err
				}
			}
			row.Status = "APPROVED"
			row.AmountReceived = amount.String()
		} else {
			row.Status = "REJECTED"
		}
		row.Reason = r.Reason
		row.ReviewerId = actor
		row.ReviewedAt = timestamppb.New(now)
		if err = tx.Save(ctx, row); err != nil {
			return nil, err
		}
		if err = tx.Audit(ctx, actor, "order:review", row); err != nil {
			return nil, err
		}
		return row, nil
	})
}
