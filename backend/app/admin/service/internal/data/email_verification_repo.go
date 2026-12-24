package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/emailverification"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/usercredential"
	appViewer "cdn-go/pkg/entgo/viewer"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/mailtext"
	passwordPolicy "cdn-go/pkg/password"
	"cdn-go/pkg/routepolicy"
	"context"
	"fmt"
	"github.com/tx7do/go-utils/trans"
	"golang.org/x/crypto/bcrypt"
	"time"
)

// emailOwner only accepts a current, enabled EMAIL alias for this portal. / 联系方式不等于恢复凭据。
func (r *CustomerRepo) emailOwner(ctx context.Context, client *ent.Client, email, portal string) (*ent.User, error) {
	u, err := client.User.Query().Where(user.EmailEQ(email), user.UserTypeEQ(appjwt.PortalUserType(portal)), user.TenantIDEQ(0)).Only(appViewer.NewSystemViewerContext(ctx))
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	alias, err := client.UserCredential.Query().Where(usercredential.TenantIDEQ(0), usercredential.UserIDEQ(u.ID), usercredential.IdentityTypeEQ(usercredential.IdentityTypeEmail), usercredential.IdentifierEQ(email), usercredential.StatusEQ(usercredential.StatusEnabled)).Exist(appViewer.NewSystemViewerContext(ctx))
	if err != nil {
		return nil, err
	}
	if !alias {
		return nil, nil
	}
	if portal == appjwt.AudienceUser {
		verified, err := client.CustomerProfile.Query().Where(customerprofile.UserIDEQ(uint64(u.ID)), customerprofile.EmailVerifiedAtNotNil()).Exist(ctx)
		if err != nil {
			return nil, err
		}
		if !verified {
			return nil, nil
		}
	}
	return u, nil
}

// IssueEmail creates/replaces verification material and encrypted delivery atomically. / 冷却跨用途，投递与校验材料同事务。
func (r *CustomerRepo) IssueEmail(ctx context.Context, portal, purpose, email string, uid uint32) error {
	if purpose == "RESET_PASSWORD" {
		ctx = biz.WithLicenseAction(ctx, routepolicy.LicenseSecurity)
	}
	address, err := biz.NormalizeMasterEmail(email)
	if err != nil {
		return err
	}
	if portal != appjwt.AudienceAdmin && portal != appjwt.AudienceUser {
		return biz.CustomerError("FORBIDDEN")
	}
	if purpose != "REGISTER" && purpose != "RESET_PASSWORD" && purpose != "BIND_EMAIL" {
		return biz.CustomerError("INVALID_REQUEST")
	}
	if purpose == "BIND_EMAIL" && uid == 0 {
		return biz.CustomerError("FORBIDDEN")
	}
	if _, err = r.SMTP(ctx); err != nil {
		return err
	}
	code, err := biz.NewEmailCode()
	if err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(code), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if err := r.lock(ctx, tx, "email:"+portal+":"+address); err != nil {
			return err
		}
		now := r.Now()
		latest, e := tx.EmailVerification.Query().Where(emailverification.PortalEQ(portal), emailverification.EmailEQ(address)).Order(ent.Desc(emailverification.FieldSentAt)).First(ctx)
		if e != nil && !ent.IsNotFound(e) {
			return e
		}
		if latest != nil && biz.EmailCooldownActive(now, latest.SentAt) {
			return biz.CustomerError("EMAIL_COOLDOWN")
		}
		version := uint64(0)
		deliver := true
		switch purpose {
		case "REGISTER":
			row, e := r.registrationRow(ctx, tx, false)
			if e != nil {
				return e
			}
			cfg, e := registrationDTO(row)
			if e != nil {
				return e
			}
			if !cfg.Enabled {
				return biz.CustomerError("REGISTRATION_DISABLED")
			}
			if portal != appjwt.AudienceUser {
				return biz.CustomerError("FORBIDDEN")
			}
		case "RESET_PASSWORD":
			owner, e := r.emailOwner(ctx, tx.Client(), address, portal)
			if e != nil {
				return e
			}
			if owner == nil {
				uid = 0
				deliver = false
			} else {
				uid = owner.ID
				if e = ensureAccountSecurity(ctx, tx.Client(), uid); e != nil {
					return e
				}
				state, e := tx.AccountSecurity.Query().Where(accountsecurityByUser(uid)).Only(ctx)
				if e != nil {
					return e
				}
				version = state.Version
			}
		case "BIND_EMAIL":
			u, e := tx.User.Query().Where(user.IDEQ(uid), user.UserTypeEQ(appjwt.PortalUserType(portal)), user.TenantIDEQ(0)).Only(ctx)
			if e != nil {
				return e
			}
			if u.Status == nil || *u.Status != user.StatusNormal {
				return biz.CustomerError("FORBIDDEN")
			}
			if e = ensureAccountSecurity(ctx, tx.Client(), uid); e != nil {
				return e
			}
			state, e := tx.AccountSecurity.Query().Where(accountsecurityByUser(uid)).Only(ctx)
			if e != nil {
				return e
			}
			version = state.Version
		}
		old, e := tx.EmailVerification.Query().Where(emailverification.PortalEQ(portal), emailverification.EmailEQ(address), emailverification.PurposeEQ(emailverification.Purpose(purpose)), emailverification.OwnerIDEQ(uint64(uid))).Only(ctx)
		if e != nil && !ent.IsNotFound(e) {
			return e
		}
		var row *ent.EmailVerification
		previous := []map[string]string{}
		if old != nil {
			for _, entry := range old.PreviousCodes {
				until, err := time.Parse(time.RFC3339Nano, entry["expires"])
				if err != nil {
					return err
				}
				if now.Before(until) {
					previous = append(previous, entry)
				}
			}
			if now.Before(old.ExpiresAt) {
				previous = append(previous, map[string]string{"hash": old.CodeHash, "expires": old.ExpiresAt.Format(time.RFC3339Nano)})
			}
			code, e = biz.FreshEmailCode(biz.NewEmailCode, func(candidate string) bool {
				for _, entry := range previous {
					if bcrypt.CompareHashAndPassword([]byte(entry["hash"]), []byte(candidate)) == nil {
						return true
					}
				}
				return false
			})
			if e != nil {
				return e
			}
			hash, e = bcrypt.GenerateFromPassword([]byte(code), bcrypt.DefaultCost)
			if e != nil {
				return e
			}
		}
		if old == nil {
			row, e = tx.EmailVerification.Create().SetPortal(portal).SetEmail(address).SetPurpose(emailverification.Purpose(purpose)).SetOwnerID(uint64(uid)).SetSecurityVersion(version).SetCodeHash(string(hash)).SetSentAt(now).SetExpiresAt(now.Add(biz.EmailCodeTTL)).Save(ctx)
		} else {
			row, e = tx.EmailVerification.UpdateOneID(old.ID).SetSecurityVersion(version).SetCodeHash(string(hash)).SetPreviousCodes(previous).SetAttempts(0).ClearConsumedAt().SetSentAt(now).SetExpiresAt(now.Add(biz.EmailCodeTTL)).Save(ctx)
		}
		if e != nil {
			return e
		}
		expires := now.Add(biz.EmailCodeTTL)
		if !deliver {
			return nil
		}
		return r.enqueueMasterMail(ctx, tx, biz.MasterMail{To: address, Subject: brandIn(ctx, tx.Client(), mailtext.LocaleEnUS) + " email verification", Body: fmt.Sprintf("Your verification code is %s. It expires in 10 minutes.", code), VerificationID: row.ID, VerificationHash: row.CodeHash}, &expires)
	})
}
func (r *CustomerRepo) consumeEmail(ctx context.Context, tx *ent.Tx, portal, purpose, email, code string, uid uint32, version uint64) (bool, error) {
	q := tx.EmailVerification.Query().Where(emailverification.PortalEQ(portal), emailverification.EmailEQ(email), emailverification.PurposeEQ(emailverification.Purpose(purpose)), emailverification.OwnerIDEQ(uint64(uid)))
	if r.driver == "postgres" {
		q.ForUpdate()
	}
	row, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !biz.EmailCodeAvailable(r.Now(), row.ExpiresAt, row.Attempts, row.ConsumedAt != nil) || row.SecurityVersion != version {
		return false, nil
	}
	if !biz.ValidEmailCodeFormat(code) || bcrypt.CompareHashAndPassword([]byte(row.CodeHash), []byte(code)) != nil {
		return false, tx.EmailVerification.UpdateOneID(row.ID).AddAttempts(1).Exec(ctx)
	}
	return true, tx.EmailVerification.UpdateOneID(row.ID).SetConsumedAt(r.Now()).Exec(ctx)
}
func (r *CustomerRepo) invalidateEmailCodes(ctx context.Context, tx *ent.Tx, uid uint32, email string) error {
	conditions := []predicate.EmailVerification{emailverification.OwnerIDEQ(uint64(uid))}
	if email != "" {
		conditions = append(conditions, emailverification.EmailEQ(email))
	}
	_, err := tx.EmailVerification.Update().Where(emailverification.Or(conditions...)).SetConsumedAt(r.Now()).Save(ctx)
	return err
}
func (r *CustomerRepo) RegisterCustomer(ctx context.Context, req *pb.RegisterCustomerRequest) error {
	if req == nil {
		return biz.CustomerError("INVALID_REQUEST")
	}
	d := &pb.Customer{Username: trans.Ptr(req.Username), Nickname: trans.Ptr(req.Nickname), Email: trans.Ptr(req.Email)}
	if err := biz.ValidateCustomerInput(d, true); err != nil {
		return err
	}
	hash, err := r.passwordHash(ctx, req.Password)
	if err != nil {
		return err
	}
	accepted := false
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := r.registrationRow(ctx, tx, true)
		if e != nil {
			return e
		}
		cfg, e := registrationDTO(row)
		if e != nil {
			return e
		}
		if !cfg.Enabled {
			return biz.CustomerError("REGISTRATION_DISABLED")
		}
		accepted, e = r.consumeEmail(ctx, tx, appjwt.AudienceUser, "REGISTER", d.GetEmail(), req.Code, 0, 0)
		if e != nil || !accepted {
			return e
		}
		d.UserGroupId = &cfg.DefaultUserGroupId
		_, e = r.createCustomerTx(ctx, tx, d, hash, true)
		return e
	})
	if err != nil {
		return err
	}
	if !accepted {
		return biz.CustomerError("INVALID_EMAIL_CODE")
	}
	return nil
}
func (r *CustomerRepo) BindEmail(ctx context.Context, portal string, uid uint32, email, code, currentPassword string) error {
	if uid == 0 || (portal != appjwt.AudienceUser && portal != appjwt.AudienceAdmin) {
		return biz.CustomerError("FORBIDDEN")
	}
	address, err := biz.NormalizeMasterEmail(email)
	if err != nil {
		return err
	}
	accepted := false
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		u, state, e := r.lockIdentity(ctx, tx, uid, portal)
		if e != nil {
			return e
		}
		if u.Status == nil || *u.Status != user.StatusNormal {
			return biz.CustomerError("FORBIDDEN")
		}
		if portal == appjwt.AudienceUser {
			plain, e := decryptCustomerPassword(currentPassword)
			if e != nil {
				return e
			}
			defer clear(plain)
			cred, e := tx.UserCredential.Query().Where(usercredential.UserIDEQ(uid), usercredential.TenantIDEQ(0), usercredential.IdentityTypeEQ(usercredential.IdentityTypeUsername)).Only(ctx)
			if e != nil {
				return e
			}
			if cred.Credential == nil || !r.credentials.verifyCredential(cred.CredentialType, string(plain), *cred.Credential) {
				return biz.CustomerError("INVALID_PASSWORD")
			}
		}
		accepted, e = r.consumeEmail(ctx, tx, portal, "BIND_EMAIL", address, code, uid, state.Version)
		if e != nil || !accepted {
			return e
		}
		if e = r.invalidateEmail(ctx, tx, uid, valueString(u.Email)); e != nil {
			return e
		}
		if e = tx.User.UpdateOneID(uid).SetEmail(address).Exec(ctx); e != nil {
			return e
		}
		if e = r.setEmailAlias(ctx, tx, uid, address); e != nil {
			return e
		}
		if portal == appjwt.AudienceUser {
			count, e := tx.CustomerProfile.Update().Where(customerprofile.UserIDEQ(uint64(uid))).SetEmailVerifiedAt(r.Now()).AddRevision(1).Save(ctx)
			if e != nil {
				return e
			}
			if count != 1 {
				return biz.CustomerError("NOT_FOUND")
			}
		}
		return tx.AccountSecurity.UpdateOneID(state.ID).AddVersion(1).Exec(ctx)
	})
	if err != nil {
		return err
	}
	if !accepted {
		return biz.CustomerError("INVALID_EMAIL_CODE")
	}
	return nil
}
func (r *CustomerRepo) ResetEmailPassword(ctx context.Context, portal, email, code, encrypted string) error {
	ctx = biz.WithLicenseAction(ctx, routepolicy.LicenseSecurity)
	if portal != appjwt.AudienceUser && portal != appjwt.AudienceAdmin {
		return biz.CustomerError("FORBIDDEN")
	}
	address, err := biz.NormalizeMasterEmail(email)
	if err != nil {
		return err
	}
	plain, err := decryptCustomerPassword(encrypted)
	if err != nil {
		return err
	}
	defer clear(plain)
	kind := usercredential.CredentialTypePasswordHash
	hash, err := r.credentials.prepareCredential(appViewer.NewSystemViewerContext(ctx), &kind, string(plain))
	if err != nil {
		return err
	}
	accepted := false
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		owner, e := r.emailOwner(ctx, tx.Client(), address, portal)
		if e != nil {
			return e
		}
		if owner == nil {
			return nil
		}
		u, state, e := r.lockIdentity(ctx, tx, owner.ID, portal)
		if e != nil {
			return e
		}
		if valueString(u.Email) != address {
			return nil
		}
		accepted, e = r.consumeEmail(ctx, tx, portal, "RESET_PASSWORD", address, code, u.ID, state.Version)
		if e != nil || !accepted {
			return e
		}
		cred, e := tx.UserCredential.Query().Where(usercredential.UserIDEQ(u.ID), usercredential.TenantIDEQ(0), usercredential.IdentityTypeEQ(usercredential.IdentityTypeUsername)).Only(ctx)
		if e != nil {
			return e
		}
		if e = r.credentials.checkPasswordHistory(ctx, cred, string(plain)); e != nil {
			return e
		}
		history := appendPasswordHistory(cred.ExtraInfo, valueString(cred.Credential), r.credentials.configRepo.GetConfigInt(ctx, passwordPolicy.ConfigKeyHistoryCount, passwordPolicy.DefaultHistoryCount))
		if e = tx.UserCredential.UpdateOneID(cred.ID).SetCredential(hash).SetNillableExtraInfo(history).Exec(ctx); e != nil {
			return e
		}
		if e = r.invalidateEmailCodes(ctx, tx, u.ID, address); e != nil {
			return e
		}
		return tx.AccountSecurity.UpdateOneID(state.ID).AddVersion(1).Exec(ctx)
	})
	if err != nil {
		return err
	}
	if !accepted {
		return biz.CustomerError("INVALID_EMAIL_CODE")
	}
	return nil
}
func accountsecurityByUser(uid uint32) predicate.AccountSecurity {
	return accountsecurity.UserIDEQ(uint64(uid))
}
