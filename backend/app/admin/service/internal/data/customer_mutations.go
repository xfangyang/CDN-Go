package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/role"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/usercredential"
	"cdn-go/app/admin/service/internal/data/ent/usergroup"
	appjwt "cdn-go/pkg/jwt"
	"context"
	"strings"
)

func (r *CustomerRepo) createCustomerTx(ctx context.Context, tx *ent.Tx, d *pb.Customer, hash string, verified bool) (*ent.CustomerProfile, error) {
	exists, err := tx.UserGroup.Query().Where(usergroup.IDEQ(d.GetUserGroupId())).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, biz.CustomerError("NOT_FOUND")
	}
	assigned, err := tx.Role.Query().Where(role.CodeEQ(biz.CustomerRole), role.TenantIDEQ(0)).Only(ctx)
	if err != nil {
		return nil, err
	}
	status := user.StatusNormal
	if d.GetStatus() == pb.CustomerStatus_CUSTOMER_STATUS_DISABLED {
		status = user.StatusDisabled
	}
	u, err := tx.User.Create().SetUserType(appjwt.UserTypeCustomer).SetTenantID(0).SetUsername(strings.TrimSpace(d.GetUsername())).SetEmail(d.GetEmail()).SetNickname(d.GetNickname()).SetStatus(status).Save(ctx)
	if err != nil {
		return nil, err
	}
	if err = tx.UserCredential.Create().SetTenantID(0).SetUserID(u.ID).SetIdentityType(usercredential.IdentityTypeUsername).SetIdentifier(d.GetUsername()).SetCredentialType(usercredential.CredentialTypePasswordHash).SetCredential(hash).SetIsPrimary(true).SetStatus(usercredential.StatusEnabled).Exec(ctx); err != nil {
		return nil, err
	}
	if err = tx.UserRole.Create().SetTenantID(0).SetUserID(u.ID).SetRoleID(assigned.ID).SetIsPrimary(true).Exec(ctx); err != nil {
		return nil, err
	}
	if err = tx.AccountSecurity.Create().SetUserID(uint64(u.ID)).SetSeedRoleMigrated(true).Exec(ctx); err != nil {
		return nil, err
	}
	profile := tx.CustomerProfile.Create().SetUserID(uint64(u.ID)).SetUserGroupID(d.GetUserGroupId()).SetRemark(d.GetRemark())
	if status == user.StatusDisabled {
		profile.SetStatus(customerprofile.StatusDISABLED)
	}
	if verified {
		profile.SetEmailVerifiedAt(r.Now())
		if err = r.setEmailAlias(ctx, tx, u.ID, d.GetEmail()); err != nil {
			return nil, err
		}
	}
	return profile.Save(ctx)
}
func (r *CustomerRepo) CreateCustomer(ctx context.Context, req *pb.CreateCustomerRequest) (result *pb.Customer, err error) {
	if req == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	if err = biz.ValidateCustomerInput(req.Data, true); err != nil {
		return nil, err
	}
	hash, err := r.passwordHash(ctx, req.Password)
	if err != nil {
		return nil, err
	}
	var id uint64
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := r.registrationRow(ctx, tx, true)
		if e != nil {
			return e
		}
		cfg, e := registrationDTO(row)
		if e != nil {
			return e
		}
		if req.Data.GetUserGroupId() == 0 {
			req.Data.UserGroupId = &cfg.DefaultUserGroupId
		}
		p, e := r.createCustomerTx(ctx, tx, req.Data, hash, false)
		if e == nil {
			id = p.ID
		}
		return e
	})
	if err != nil {
		return nil, err
	}
	return r.GetCustomer(ctx, id)
}
func (r *CustomerRepo) UpdateCustomer(ctx context.Context, req *pb.UpdateCustomerRequest) (result *pb.Customer, err error) {
	if req == nil || req.Data == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	fields, err := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), "nickname", "email", "user_group_id", "status", "remark")
	if err != nil {
		return nil, err
	}
	if err = biz.ValidateCustomerInput(req.Data, false); err != nil {
		return nil, err
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := r.registrationRow(ctx, tx, true); e != nil {
			return e
		}
		p, e := tx.CustomerProfile.Get(ctx, req.Id)
		if ent.IsNotFound(e) {
			return biz.CustomerError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		u, state, e := r.lockIdentity(ctx, tx, uint32(p.UserID), appjwt.AudienceUser)
		if e != nil {
			return e
		}
		// Self binding also changes this profile while holding the identity lock.
		// Read the revision after that lock, so a pending admin edit cannot overwrite it.
		p, e = tx.CustomerProfile.Get(ctx, req.Id)
		if e != nil {
			return e
		}
		if p.Revision != req.Revision {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		update := tx.User.UpdateOneID(u.ID)
		profile := tx.CustomerProfile.UpdateOneID(p.ID).AddRevision(1)
		securityChange := false
		if fields["nickname"] {
			update.SetNickname(req.Data.GetNickname())
		}
		if fields["email"] && valueString(u.Email) != req.Data.GetEmail() {
			if e = r.invalidateEmail(ctx, tx, u.ID, valueString(u.Email)); e != nil {
				return e
			}
			update.SetEmail(req.Data.GetEmail())
			profile.ClearEmailVerifiedAt()
			securityChange = true
		}
		if fields["user_group_id"] {
			exists, e := tx.UserGroup.Query().Where(usergroup.IDEQ(req.Data.GetUserGroupId())).Exist(ctx)
			if e != nil {
				return e
			}
			if !exists {
				return biz.CustomerError("NOT_FOUND")
			}
			profile.SetUserGroupID(req.Data.GetUserGroupId())
		}
		if fields["status"] {
			if req.Data.GetStatus() == pb.CustomerStatus_CUSTOMER_STATUS_DISABLED {
				update.SetStatus(user.StatusDisabled)
				profile.SetStatus(customerprofile.StatusDISABLED)
			} else {
				update.SetStatus(user.StatusNormal)
				profile.SetStatus(customerprofile.StatusACTIVE)
			}
			securityChange = true
		}
		if fields["remark"] {
			profile.SetRemark(req.Data.GetRemark())
		}
		if e = update.Exec(ctx); e != nil {
			return e
		}
		if e = profile.Exec(ctx); e != nil {
			return e
		}
		if securityChange {
			return tx.AccountSecurity.UpdateOneID(state.ID).AddVersion(1).Exec(ctx)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.GetCustomer(ctx, req.Id)
}
func (r *CustomerRepo) setEmailAlias(ctx context.Context, tx *ent.Tx, uid uint32, email string) error {
	return tx.UserCredential.Create().SetTenantID(0).SetUserID(uid).SetIdentityType(usercredential.IdentityTypeEmail).SetIdentifier(email).SetCredentialType(usercredential.CredentialTypeCustom).SetCredential("verified-email-alias").SetIsPrimary(false).SetStatus(usercredential.StatusEnabled).Exec(ctx)
}
