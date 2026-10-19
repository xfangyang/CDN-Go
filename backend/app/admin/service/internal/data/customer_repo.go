package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/accountsecurity"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/usercredential"
	appViewer "cdn-go/pkg/entgo/viewer"
	appjwt "cdn-go/pkg/jwt"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	entCrud "github.com/tx7do/go-crud/entgo"
	utilcrypto "github.com/tx7do/go-utils/crypto"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/timestamppb"
	"strconv"
	"strings"
	"time"
)

type CustomerRepo struct {
	License     *LicenseRuntimeRepo
	client      *ent.Client
	credentials *UserCredentialRepo
	secrets     biz.SecretStore
	driver      string
	Now         func() time.Time
}

func NewCustomerRepo(ctx *bootstrap.Context, client *entCrud.EntClient[*ent.Client], credentials *UserCredentialRepo, secrets biz.SecretStore) *CustomerRepo {
	return &CustomerRepo{client: client.Client(), credentials: credentials, secrets: secrets, driver: driverNameOf(ctx), Now: func() time.Time { return time.Now().UTC() }}
}
func (r *CustomerRepo) transaction(ctx context.Context, run func(context.Context, *ent.Tx) error) (err error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	// Persist observed time/denials independently of a later business rollback. / 独立保存可信时间与拒绝状态。
	if r.License != nil {
		if _, _, _, e := r.License.state(ctx); e != nil {
			return e
		}
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback())
			if ent.IsConstraintError(err) {
				err = biz.CustomerError("CONFLICT")
			}
		}
	}()
	if r.License != nil {
		if _, err = r.License.row(ctx, tx.Client(), true); err != nil {
			return err
		}
	}
	if err = run(ctx, tx); err != nil {
		return err
	}
	err = tx.Commit()
	committed = err == nil
	return err
}
func (r *CustomerRepo) lock(ctx context.Context, tx *ent.Tx, key string) error {
	if r.driver != "postgres" {
		return nil
	}
	hash := sha256.Sum256([]byte("cdn-go/master/" + key))
	_, err := tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(binary.BigEndian.Uint64(hash[:8])))
	return err
}
func (r *CustomerRepo) Initialize(ctx context.Context) error {
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if err := r.lock(ctx, tx, "registration-settings"); err != nil {
			return err
		}
		existing, err := tx.CDNSetting.Query().Where(cdnsetting.SectionEQ("user"), cdnsetting.KeyEQ("registration")).Exist(ctx)
		if err != nil {
			return err
		}
		if !existing {
			group, err := tx.UserGroup.Create().SetName("默认用户组").SetIsDefault(true).Save(ctx)
			if err != nil {
				return err
			}
			if err = tx.CDNSetting.Create().SetSection("user").SetKey("registration").SetValueJSON(map[string]any{"enabled": false, "default_group_id": fmt.Sprint(group.ID)}).Exec(ctx); err != nil {
				return err
			}
		}
		if err = tx.CDNSetting.CreateBulk(tx.CDNSetting.Create().SetSection("mail").SetKey("smtp").SetValueJSON(map[string]any{})).OnConflictColumns(cdnsetting.FieldSection, cdnsetting.FieldKey).DoNothing().Exec(ctx); err != nil {
			return err
		}
		row, err := r.registrationRow(ctx, tx, true)
		if err != nil {
			return err
		}
		cfg, err := registrationDTO(row)
		if err != nil {
			return err
		}
		if err = initializeSystemSettings(ctx, tx); err != nil {
			return err
		}
		return r.initializeCustomerProfiles(ctx, tx, cfg.DefaultUserGroupId)
	})
}
func (r *CustomerRepo) registrationRow(ctx context.Context, tx *ent.Tx, locked bool) (*ent.CDNSetting, error) {
	q := tx.CDNSetting.Query().Where(cdnsetting.SectionEQ("user"), cdnsetting.KeyEQ("registration"))
	if locked && r.driver == "postgres" {
		q.ForUpdate()
	}
	return q.Only(ctx)
}
func registrationDTO(row *ent.CDNSetting) (*pb.RegistrationSetting, error) {
	raw, err := json.Marshal(row.ValueJSON)
	if err != nil {
		return nil, err
	}
	var value struct {
		Enabled        bool   `json:"enabled"`
		DefaultGroupID string `json:"default_group_id"`
	}
	if err = json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	id, err := strconv.ParseUint(value.DefaultGroupID, 10, 64)
	if err != nil || id == 0 {
		return nil, biz.CustomerError("INVALID_SETTINGS")
	}
	return &pb.RegistrationSetting{Enabled: value.Enabled, DefaultUserGroupId: id, Revision: row.Revision}, nil
}
func (r *CustomerRepo) GetRegistration(ctx context.Context) (*pb.RegistrationSetting, error) {
	row, err := r.client.CDNSetting.Query().Where(cdnsetting.SectionEQ("user"), cdnsetting.KeyEQ("registration")).Only(ctx)
	if err != nil {
		return nil, err
	}
	return registrationDTO(row)
}
func (r *CustomerRepo) UpdateRegistration(ctx context.Context, req *pb.UpdateRegistrationSettingRequest) (result *pb.RegistrationSetting, err error) {
	if req == nil || req.Data == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	if _, err = biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), "enabled"); err != nil {
		return nil, err
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := r.registrationRow(ctx, tx, true)
		if e != nil {
			return e
		}
		if row.Revision != req.Revision {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		current, e := registrationDTO(row)
		if e != nil {
			return e
		}
		row, e = tx.CDNSetting.UpdateOneID(row.ID).SetRevision(row.Revision + 1).SetValueJSON(map[string]any{"enabled": req.Data.Enabled, "default_group_id": fmt.Sprint(current.DefaultUserGroupId)}).Save(ctx)
		if e != nil {
			return e
		}
		result, e = registrationDTO(row)
		return e
	})
	return result, err
}
func decryptCustomerPassword(encrypted string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, biz.CustomerError("INVALID_PASSWORD")
	}
	value, err := utilcrypto.AesDecrypt(raw, utilcrypto.DefaultAESKey, nil)
	if err != nil {
		return nil, biz.CustomerError("INVALID_PASSWORD")
	}
	return value, nil
}
func (r *CustomerRepo) passwordHash(ctx context.Context, encrypted string) (string, error) {
	plain, err := decryptCustomerPassword(encrypted)
	if err != nil {
		return "", err
	}
	defer clear(plain)
	kind := usercredential.CredentialTypePasswordHash
	return r.credentials.prepareCredential(appViewer.NewSystemViewerContext(ctx), &kind, string(plain))
}
func (r *CustomerRepo) lockIdentity(ctx context.Context, tx *ent.Tx, uid uint32, portal string) (*ent.User, *ent.AccountSecurity, error) {
	if err := ensureAccountSecurity(ctx, tx.Client(), uid); err != nil {
		return nil, nil, err
	}
	sq := tx.AccountSecurity.Query().Where(accountsecurity.UserIDEQ(uint64(uid)))
	if r.driver == "postgres" {
		sq.ForUpdate()
	}
	state, err := sq.Only(ctx)
	if err != nil {
		return nil, nil, err
	}
	u, err := tx.User.Query().Where(user.IDEQ(uid), user.TenantIDEQ(0), user.UserTypeEQ(appjwt.PortalUserType(portal))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil, biz.CustomerError("NOT_FOUND")
	}
	return u, state, err
}
func (r *CustomerRepo) invalidateEmail(ctx context.Context, tx *ent.Tx, uid uint32, old string) error {
	if _, err := tx.UserCredential.Delete().Where(usercredential.UserIDEQ(uid), usercredential.TenantIDEQ(0), usercredential.IdentityTypeEQ(usercredential.IdentityTypeEmail)).Exec(ctx); err != nil {
		return err
	}
	return r.invalidateEmailCodes(ctx, tx, uid, old)
}
func customerDTO(p *ent.CustomerProfile, u *ent.User) *pb.Customer {
	status := pb.CustomerStatus_CUSTOMER_STATUS_ACTIVE
	if p.Status == customerprofile.StatusDISABLED {
		status = pb.CustomerStatus_CUSTOMER_STATUS_DISABLED
	}
	return &pb.Customer{Id: p.ID, UserId: p.UserID, Username: u.Username, Nickname: u.Nickname, Email: u.Email, EmailVerified: p.EmailVerifiedAt != nil, UserGroupId: trans.Ptr(p.UserGroupID), Status: &status, Remark: &p.Remark, Revision: p.Revision, CreatedAt: timestamppb.New(p.CreatedAt), UpdatedAt: timestamppb.New(p.UpdatedAt)}
}
func (r *CustomerRepo) GetCustomer(ctx context.Context, id uint64) (*pb.Customer, error) {
	p, err := r.client.CustomerProfile.Query().Where(customerprofile.IDEQ(id)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.CustomerError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	u, err := r.client.User.Query().Where(user.IDEQ(uint32(p.UserID)), user.UserTypeEQ(appjwt.UserTypeCustomer), user.TenantIDEQ(0)).Only(appViewer.NewSystemViewerContext(ctx))
	if err != nil {
		return nil, err
	}
	return customerDTO(p, u), nil
}

// Profile exposes only self-owned contact data, never administrator notes. / 本人资料不返回管理备注。
func (r *CustomerRepo) Profile(ctx context.Context, uid uint32) (*pb.CustomerProfile, error) {
	u, err := r.client.User.Query().Where(user.IDEQ(uid), user.UserTypeEQ(appjwt.UserTypeCustomer), user.TenantIDEQ(0)).Only(appViewer.NewSystemViewerContext(ctx))
	if err != nil {
		return nil, err
	}
	p, err := r.client.CustomerProfile.Query().Where(customerprofile.UserIDEQ(uint64(uid))).Only(ctx)
	if err != nil {
		return nil, err
	}
	return &pb.CustomerProfile{UserId: uint64(uid), Username: strings.TrimSpace(valueString(u.Username)), Nickname: valueString(u.Nickname), Email: valueString(u.Email), EmailVerified: p.EmailVerifiedAt != nil, PhoneAvailable: false}, nil
}
func valueString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
