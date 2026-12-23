package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/activationcode"
	"cdn-go/app/license/service/internal/data/ent/binding"
	"cdn-go/app/license/service/internal/data/ent/license"
	"cdn-go/app/license/service/internal/data/ent/order"
	"cdn-go/app/license/service/internal/data/ent/storeaccount"
	"context"
	"google.golang.org/protobuf/types/known/timestamppb"
	"math"
	"time"
)

func (r *StoreRepo) ClaimActivation(ctx context.Context, who biz.StoreIdentity, id uint64, reclaim bool, hash string, now time.Time, ttl time.Duration) (result *pb.ClaimActivationResponse, err error) {
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		if _, err := tx.StoreAccount.Query().Where(storeaccount.AccountIDEQ(who.AccountID), storeaccount.CustomerIDEQ(who.CustomerID), storeaccount.EmailVerifiedAtNotNil()).ForShare().Only(ctx); err != nil {
			return readError(err)
		}
		o, err := tx.Order.Query().Where(order.IDEQ(id), order.CustomerIDEQ(who.CustomerID)).ForUpdate().Only(ctx)
		if err != nil {
			return readError(err)
		}
		if o.Status != order.StatusAPPROVED || o.LicenseID == nil {
			return biz.AdminError("RESOURCE_CONFLICT")
		}
		l, err := tx.License.Query().Where(license.IDEQ(*o.LicenseID), license.CustomerIDEQ(who.CustomerID)).ForUpdate().Only(ctx)
		if err != nil {
			return readError(err)
		}
		result, err = newActivation(ctx, tx, l, &o.ID, reclaim, hash, now, ttl)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ClaimLicenseActivation gives a customer a code for a licence they own,
// whether it came from an order or was created by the seller.
func (r *StoreRepo) ClaimLicenseActivation(ctx context.Context, who biz.StoreIdentity, id uint64, reclaim bool, hash string, now time.Time, ttl time.Duration) (result *pb.ClaimActivationResponse, err error) {
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		if _, err := tx.StoreAccount.Query().Where(storeaccount.AccountIDEQ(who.AccountID), storeaccount.CustomerIDEQ(who.CustomerID), storeaccount.EmailVerifiedAtNotNil()).ForShare().Only(ctx); err != nil {
			return readError(err)
		}
		l, err := tx.License.Query().Where(license.IDEQ(id), license.CustomerIDEQ(who.CustomerID)).ForUpdate().Only(ctx)
		if err != nil {
			return readError(err)
		}
		result, err = newActivation(ctx, tx, l, nil, reclaim, hash, now, ttl)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// IssueActivation is the seller's side: any open code is voided and the action
// is written to the change log without the code.
func (r *AdminRepo) IssueActivation(ctx context.Context, actor, id, revision uint64, reason, hash string, now time.Time, ttl time.Duration) (result *pb.ClaimActivationResponse, err error) {
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		l, err := tx.License.Query().Where(license.IDEQ(id)).ForUpdate().Only(ctx)
		if err != nil {
			return readError(err)
		}
		if l.Revision != revision {
			return biz.AdminError("CONFLICT_REVISION")
		}
		result, err = newActivation(ctx, tx, l, nil, true, hash, now, ttl)
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, "license:activation-code", reason, l.ID, l.CustomerID, map[string]string{"purpose": result.Purpose, "expires_at": result.ExpiresAt.AsTime().UTC().Format(time.RFC3339)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// newActivation stores the hash of a new code for a locked, unbound, active licence.
func newActivation(ctx context.Context, tx *ent.Tx, l *ent.License, orderID *uint64, reclaim bool, hash string, now time.Time, ttl time.Duration) (*pb.ClaimActivationResponse, error) {
	bound, err := tx.Binding.Query().Where(binding.LicenseIDEQ(l.ID), binding.ReleasedAtIsNil()).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if bound || l.Status != license.StatusACTIVE || l.BindingGeneration >= math.MaxInt64 {
		return nil, biz.AdminError("LICENSE_STATE_INVALID")
	}
	q := tx.ActivationCode.Query().Where(activationcode.LicenseIDEQ(l.ID), activationcode.ConsumedAtIsNil(), activationcode.RevokedAtIsNil())
	exists, err := q.Exist(ctx)
	if err != nil {
		return nil, err
	}
	if exists && !reclaim {
		return nil, biz.AdminError("RESOURCE_CONFLICT")
	}
	if reclaim {
		if err = tx.ActivationCode.Update().Where(activationcode.LicenseIDEQ(l.ID), activationcode.ConsumedAtIsNil(), activationcode.RevokedAtIsNil()).SetRevokedAt(now).Exec(ctx); err != nil {
			return nil, err
		}
	}
	purpose := activationcode.PurposeINITIAL
	if l.FirstActivatedAt != nil {
		purpose = activationcode.PurposeREBIND
	}
	expires := now.Add(ttl)
	if err = tx.ActivationCode.Create().SetLicenseID(l.ID).SetNillableOrderID(orderID).SetCodeHash(hash).SetPurpose(purpose).SetGeneration(l.BindingGeneration + 1).SetExpiresAt(expires).Exec(ctx); err != nil {
		return nil, err
	}
	return &pb.ClaimActivationResponse{Purpose: string(purpose), ExpiresAt: timestamppb.New(expires)}, nil
}
