package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/account"
	"cdn-go/app/license/service/internal/data/ent/accountrole"
	"cdn-go/app/license/service/internal/data/ent/predicate"
	"cdn-go/app/license/service/internal/data/ent/role"
	"cdn-go/app/license/service/internal/data/ent/rolepermission"
	"cdn-go/pkg/listquery"
	"cdn-go/pkg/password"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"golang.org/x/crypto/bcrypt"
	"regexp"
	"strings"
)

var roleCode = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)

func (r *AdminRepo) SaveRole(ctx context.Context, actor, id, revision uint64, d *pb.Role) (result *pb.Role, err error) {
	if d == nil || !roleCode.MatchString(d.Code) || strings.HasPrefix(d.Code, "sys") || strings.TrimSpace(d.Name) == "" || len(d.Name) > 100 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		if err := validatePermissionIDs(ctx, tx, d.PermissionIds); err != nil {
			return err
		}
		var row *ent.Role
		if id == 0 {
			row, err = tx.Role.Create().SetCode(d.Code).SetName(d.Name).Save(ctx)
		} else {
			old, e := tx.Role.Query().Where(role.IDEQ(id)).ForUpdate().Only(ctx)
			if e != nil {
				return readError(e)
			}
			if revision == 0 || old.Revision != revision {
				return biz.AdminError("CONFLICT_REVISION")
			}
			if old.Code != d.Code {
				return biz.AdminError("INVALID_REQUEST")
			}
			row, err = old.Update().SetName(d.Name).AddRevision(1).Save(ctx)
		}
		if err != nil {
			return err
		}
		if _, err = tx.RolePermission.Delete().Where(rolepermission.RoleIDEQ(row.ID)).Exec(ctx); err != nil {
			return err
		}
		for _, pid := range d.PermissionIds {
			if err = tx.RolePermission.Create().SetRoleID(row.ID).SetPermissionID(pid).Exec(ctx); err != nil {
				return err
			}
		}
		result = &pb.Role{Id: row.ID, Revision: row.Revision, Code: row.Code, Name: row.Name, PermissionIds: d.PermissionIds}
		return audit(ctx, tx, actor, "role:save", "", 0, 0, map[string]string{"id": uintString(row.ID)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func validatePermissionIDs(ctx context.Context, tx *ent.Tx, ids []uint64) error {
	seen := map[uint64]bool{}
	for _, id := range ids {
		if id == 0 || seen[id] {
			return biz.AdminError("INVALID_REQUEST")
		}
		seen[id] = true
		if _, err := tx.Permission.Get(ctx, id); err != nil {
			return readError(err)
		}
	}
	return nil
}
func (r *AdminRepo) RolePermissions(ctx context.Context, items []*pb.Role) error {
	for _, item := range items {
		links, err := r.data.Client.RolePermission.Query().Where(rolepermission.RoleIDEQ(item.Id)).All(ctx)
		if err != nil {
			return err
		}
		for _, link := range links {
			item.PermissionIds = append(item.PermissionIds, link.PermissionID)
		}
	}
	return nil
}
func (r *AdminRepo) ListAccounts(ctx context.Context, req *paging.PagingRequest) (*pb.ListSellerAccountResponse, error) {
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: []string{"id", "username", "enabled"}, SortFields: []string{"id", "username"}, UnsignedFields: map[string]int{"id": 64}}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	repo := crud.NewRepository[ent.AccountQuery, ent.AccountSelect, ent.AccountCreate, ent.AccountCreateBulk, ent.AccountUpdate, ent.AccountUpdateOne, ent.AccountDelete, predicate.Account, pb.SellerAccount, ent.Account](mapper.NewCopierMapper[pb.SellerAccount, ent.Account]())
	q := r.data.Client.Account.Query().Where(account.KindEQ(account.KindSELLER))
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	for _, item := range ret.Items {
		a, err := r.data.Client.Account.Get(ctx, item.Id)
		if err != nil {
			return nil, err
		}
		item.TotpConfigured = a.TotpCiphertext != nil
		links, err := r.data.Client.AccountRole.Query().Where(accountrole.AccountIDEQ(item.Id)).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, link := range links {
			item.RoleIds = append(item.RoleIds, link.RoleID)
		}
	}
	return &pb.ListSellerAccountResponse{Items: ret.Items, Total: ret.Total}, nil
}
func (r *AdminRepo) SaveAccount(ctx context.Context, actor, id, revision uint64, d *pb.SellerAccount, initial string) (result *pb.SellerAccount, err error) {
	if d == nil || strings.TrimSpace(d.Username) == "" || len(d.Username) > 100 {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	hash := ""
	if id == 0 {
		if err = password.ValidateComplexity(initial, password.DefaultMinLen); err != nil || len(initial) > 72 {
			return nil, biz.AdminError("PASSWORD_POLICY")
		}
		h, err := bcrypt.GenerateFromPassword([]byte(initial), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		hash = string(h)
	} else if initial != "" {
		return nil, biz.AdminError("INVALID_REQUEST")
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		seen := map[uint64]bool{}
		for _, rid := range d.RoleIds {
			if rid == 0 || seen[rid] {
				return biz.AdminError("INVALID_REQUEST")
			}
			seen[rid] = true
			if _, err := tx.Role.Get(ctx, rid); err != nil {
				return readError(err)
			}
		}
		var row *ent.Account
		if id == 0 {
			row, err = tx.Account.Create().SetKind(account.KindSELLER).SetUsername(d.Username).SetPasswordHash(hash).SetEnabled(d.Enabled).SetMustChangePassword(true).Save(ctx)
		} else {
			old, e := tx.Account.Query().Where(account.IDEQ(id), account.KindEQ(account.KindSELLER)).ForUpdate().Only(ctx)
			if e != nil {
				return readError(e)
			}
			if old.Revision != revision || revision == 0 {
				return biz.AdminError("CONFLICT_REVISION")
			}
			if old.Username != d.Username {
				return biz.AdminError("INVALID_REQUEST")
			}
			row, err = old.Update().SetEnabled(d.Enabled).AddRevision(1).Save(ctx)
		}
		if err != nil {
			return err
		}
		if _, err = tx.AccountRole.Delete().Where(accountrole.AccountIDEQ(row.ID)).Exec(ctx); err != nil {
			return err
		}
		for _, rid := range d.RoleIds {
			if err = tx.AccountRole.Create().SetAccountID(row.ID).SetRoleID(rid).Exec(ctx); err != nil {
				return err
			}
		}
		result = &pb.SellerAccount{Id: row.ID, Revision: row.Revision, Username: row.Username, Enabled: row.Enabled, MustChangePassword: row.MustChangePassword, TotpConfigured: row.TotpCiphertext != nil, RoleIds: d.RoleIds}
		return audit(ctx, tx, actor, "account:save", "", 0, 0, map[string]string{"id": uintString(row.ID)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
