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
		bound, err := tx.Binding.Query().Where(binding.LicenseIDEQ(l.ID), binding.ReleasedAtIsNil()).Exist(ctx)
		if err != nil {
			return err
		}
		if bound || l.Status != license.StatusACTIVE || l.BindingGeneration >= math.MaxInt64 {
			return biz.AdminError("LICENSE_STATE_INVALID")
		}
		q := tx.ActivationCode.Query().Where(activationcode.LicenseIDEQ(l.ID), activationcode.ConsumedAtIsNil(), activationcode.RevokedAtIsNil())
		exists, err := q.Exist(ctx)
		if err != nil {
			return err
		}
		if exists && !reclaim {
			return biz.AdminError("RESOURCE_CONFLICT")
		}
		if reclaim {
			if err = tx.ActivationCode.Update().Where(activationcode.LicenseIDEQ(l.ID), activationcode.ConsumedAtIsNil(), activationcode.RevokedAtIsNil()).SetRevokedAt(now).Exec(ctx); err != nil {
				return err
			}
		}
		purpose := activationcode.PurposeINITIAL
		if l.FirstActivatedAt != nil {
			purpose = activationcode.PurposeREBIND
		}
		expires := now.Add(ttl)
		if err = tx.ActivationCode.Create().SetLicenseID(l.ID).SetOrderID(o.ID).SetCodeHash(hash).SetPurpose(purpose).SetGeneration(l.BindingGeneration + 1).SetExpiresAt(expires).Exec(ctx); err != nil {
			return err
		}
		result = &pb.ClaimActivationResponse{Purpose: string(purpose), ExpiresAt: timestamppb.New(expires)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
