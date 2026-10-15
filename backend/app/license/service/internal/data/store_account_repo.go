package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/account"
	"cdn-go/app/license/service/internal/data/ent/changelog"
	"cdn-go/app/license/service/internal/data/ent/customer"
	"cdn-go/app/license/service/internal/data/ent/emailverification"
	"cdn-go/app/license/service/internal/data/ent/license"
	"cdn-go/app/license/service/internal/data/ent/order"
	"cdn-go/app/license/service/internal/data/ent/role"
	"cdn-go/app/license/service/internal/data/ent/storeaccount"
	"context"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/types/known/timestamppb"
	"time"
)

func storeLoginDTO(s *ent.StoreAccount) (*biz.StoreLoginAccount, error) {
	a, err := s.Edges.AccountOrErr()
	if err != nil {
		return nil, err
	}
	d := &pb.StoreAccount{Id: s.ID, AccountId: s.AccountID, CustomerId: s.CustomerID, Email: s.Email, TotpEnabled: a.TotpCiphertext != nil}
	if s.EmailVerifiedAt != nil {
		d.EmailVerifiedAt = timestamppb.New(*s.EmailVerifiedAt)
	}
	out := &biz.StoreLoginAccount{SellerAccount: biz.SellerAccount{ID: a.ID, Revision: a.Revision, Username: a.Username, PasswordHash: a.PasswordHash, Enabled: a.Enabled, MustChange: a.MustChangePassword, Kind: string(a.Kind)}, Profile: d}
	if a.TotpCiphertext != nil {
		out.TOTPCiphertext = *a.TotpCiphertext
	}
	return out, nil
}
func (r *StoreRepo) StoreAccountByEmail(ctx context.Context, email string) (*biz.StoreLoginAccount, error) {
	s, err := r.data.Client.StoreAccount.Query().Where(storeaccount.EmailEQ(email)).WithAccount().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return storeLoginDTO(s)
}
func (r *StoreRepo) StoreAccountByID(ctx context.Context, id uint64) (*biz.StoreLoginAccount, error) {
	s, err := r.data.Client.StoreAccount.Query().Where(storeaccount.AccountIDEQ(id)).WithAccount().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return storeLoginDTO(s)
}
func (r *StoreRepo) Permissions(ctx context.Context, id uint64) ([]string, []string, error) {
	return NewAdminRepo(r.data).Permissions(ctx, id)
}

// R-AUTH-03/04 and U-012: verification and encrypted mail enqueue commit together.
// 并发发送由邮箱/用途锁串行化，失败不会留下不可投递的验证码。
func (r *StoreRepo) IssueEmailCode(ctx context.Context, email, purpose, hash, code string, now time.Time) error {
	return r.transaction(ctx, func(tx *ent.Tx) error {
		if err := advisory(ctx, tx, "license:email:"+email); err != nil {
			return err
		}
		latest, err := tx.EmailVerification.Query().Where(emailverification.EmailEQ(email)).Order(ent.Desc(emailverification.FieldSentAt)).First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return err
		}
		if latest != nil && now.Before(latest.SentAt.Add(time.Minute)) {
			return biz.AdminError("LOGIN_RATE_LIMITED")
		}
		if purpose == "RESET_PASSWORD" {
			exists, err := tx.StoreAccount.Query().Where(storeaccount.EmailEQ(email), storeaccount.EmailVerifiedAtNotNil()).Exist(ctx)
			if err != nil {
				return err
			}
			if !exists {
				return nil
			}
		}
		old, err := tx.EmailVerification.Query().Where(emailverification.EmailEQ(email), emailverification.PurposeEQ(emailverification.Purpose(purpose))).ForUpdate().Only(ctx)
		if err == nil {
			if now.Before(old.SentAt.Add(time.Minute)) {
				return biz.AdminError("LOGIN_RATE_LIMITED")
			}
			err = tx.EmailVerification.UpdateOneID(old.ID).SetCodeHash(hash).SetAttempts(0).SetExpiresAt(now.Add(10 * time.Minute)).SetSentAt(now).ClearConsumedAt().SetUpdatedAt(now).Exec(ctx)
		} else if ent.IsNotFound(err) {
			err = tx.EmailVerification.Create().SetEmail(email).SetPurpose(emailverification.Purpose(purpose)).SetCodeHash(hash).SetExpiresAt(now.Add(10 * time.Minute)).SetSentAt(now).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
		}
		if err != nil {
			return err
		}
		return r.enqueueMail(ctx, tx, email, "CDN-Go email verification", "Your verification code is "+code+". It expires in 10 minutes.", now)
	})
}

// Wrong attempts must commit; all successful consumption and business writes remain atomic.
// 错误次数单独作为本事务结果提交，成功消费与账号写入一起提交或回滚。
func consumeEmail(ctx context.Context, tx *ent.Tx, email, purpose, code string, now time.Time) (bool, error) {
	v, err := tx.EmailVerification.Query().Where(emailverification.EmailEQ(email), emailverification.PurposeEQ(emailverification.Purpose(purpose))).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if v.ConsumedAt != nil || v.Attempts >= 5 || !now.Before(v.ExpiresAt) {
		return false, nil
	}
	if bcrypt.CompareHashAndPassword([]byte(v.CodeHash), []byte(code)) != nil {
		return false, tx.EmailVerification.UpdateOneID(v.ID).AddAttempts(1).Exec(ctx)
	}
	return true, tx.EmailVerification.UpdateOneID(v.ID).SetConsumedAt(now).Exec(ctx)
}
func (r *StoreRepo) RegisterStoreAccount(ctx context.Context, email, code, hash string, now time.Time) error {
	accepted := false
	err := r.transaction(ctx, func(tx *ent.Tx) error {
		var err error
		accepted, err = consumeEmail(ctx, tx, email, "REGISTER", code, now)
		if err != nil || !accepted {
			return err
		}
		a, err := tx.Account.Create().SetKind(account.KindSTORE).SetUsername(email).SetPasswordHash(hash).SetMustChangePassword(false).Save(ctx)
		if err != nil {
			return err
		}
		c, err := tx.Customer.Create().SetName(email).SetEmail(email).Save(ctx)
		if err != nil {
			return err
		}
		if err = tx.StoreAccount.Create().SetAccountID(a.ID).SetCustomerID(c.ID).SetEmail(email).SetEmailVerifiedAt(now).Exec(ctx); err != nil {
			return err
		}
		customerRole, err := tx.Role.Query().Where(role.CodeEQ(storeCustomerRole)).Only(ctx)
		if err != nil {
			return err
		}
		return tx.AccountRole.Create().SetAccountID(a.ID).SetRoleID(customerRole.ID).Exec(ctx)
	})
	if err != nil {
		return err
	}
	if !accepted {
		return biz.AdminError("UNAUTHENTICATED")
	}
	return nil
}
func (r *StoreRepo) ResetStorePassword(ctx context.Context, email, code, hash string, now time.Time) error {
	accepted := false
	err := r.transaction(ctx, func(tx *ent.Tx) error {
		var err error
		accepted, err = consumeEmail(ctx, tx, email, "RESET_PASSWORD", code, now)
		if err != nil || !accepted {
			return err
		}
		s, err := tx.StoreAccount.Query().Where(storeaccount.EmailEQ(email), storeaccount.EmailVerifiedAtNotNil()).ForUpdate().Only(ctx)
		if err != nil {
			return readError(err)
		}
		return tx.Account.UpdateOneID(s.AccountID).SetPasswordHash(hash).AddRevision(1).Exec(ctx)
	})
	if err != nil {
		return err
	}
	if !accepted {
		return biz.AdminError("UNAUTHENTICATED")
	}
	return nil
}
func (r *StoreRepo) SetStoreTOTP(ctx context.Context, id, revision uint64, cipher string) error {
	return r.transaction(ctx, func(tx *ent.Tx) error {
		a, err := tx.Account.Query().Where(account.IDEQ(id), account.KindEQ(account.KindSTORE)).ForUpdate().Only(ctx)
		if err != nil {
			return readError(err)
		}
		if a.Revision != revision {
			return biz.AdminError("CONFLICT_REVISION")
		}
		u := tx.Account.UpdateOneID(id).AddRevision(1)
		if cipher == "" {
			u.ClearTotpCiphertext()
		} else {
			u.SetTotpCiphertext(cipher)
		}
		return u.Exec(ctx)
	})
}
func (r *StoreRepo) LinkStoreCustomer(ctx context.Context, actor uint64, req *pb.LinkStoreCustomerRequest) (result *pb.StoreAccount, err error) {
	if req == nil || req.Id == 0 || req.CustomerId == 0 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		s, e := tx.StoreAccount.Query().Where(storeaccount.IDEQ(req.Id)).ForUpdate().Only(ctx)
		if e != nil {
			return readError(e)
		}
		if s.EmailVerifiedAt == nil {
			return biz.AdminError("FORBIDDEN")
		}
		// Lock customers in ID order so link and concurrent order creation cannot race ownership.
		if _, e = tx.Customer.Query().Where(customer.IDIn(s.CustomerID, req.CustomerId)).Order(ent.Asc(customer.FieldID)).ForUpdate().All(ctx); e != nil {
			return e
		}
		if _, e = tx.Customer.Get(ctx, req.CustomerId); e != nil {
			return readError(e)
		}
		if s.CustomerID != req.CustomerId {
			used, e := tx.License.Query().Where(license.CustomerIDEQ(s.CustomerID)).Exist(ctx)
			if e != nil {
				return e
			}
			orders, e := tx.Order.Query().Where(order.CustomerIDEQ(s.CustomerID)).Exist(ctx)
			if e != nil {
				return e
			}
			if used || orders {
				return biz.AdminError("RESOURCE_CONFLICT")
			}
			history, e := tx.ChangeLog.Query().Where(changelog.CustomerIDEQ(s.CustomerID)).Exist(ctx)
			if e != nil {
				return e
			}
			if history {
				return biz.AdminError("RESOURCE_CONFLICT")
			}
			if e = tx.StoreAccount.UpdateOneID(s.ID).SetCustomerID(req.CustomerId).Exec(ctx); e != nil {
				return e
			}
			if e = tx.Account.UpdateOneID(s.AccountID).AddRevision(1).Exec(ctx); e != nil {
				return e
			}
		}
		row, e := tx.StoreAccount.Query().Where(storeaccount.IDEQ(s.ID)).WithAccount().Only(ctx)
		if e != nil {
			return e
		}
		a, e := storeLoginDTO(row)
		if e != nil {
			return e
		}
		result = a.Profile
		return audit(ctx, tx, actor, "store:link-customer", "", 0, req.CustomerId, map[string]string{"store_account_id": uintString(s.ID), "previous_customer_id": uintString(s.CustomerID)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
