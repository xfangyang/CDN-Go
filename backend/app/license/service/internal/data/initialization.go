package data

import (
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/account"
	"cdn-go/app/license/service/internal/data/ent/setting"
	"cdn-go/pkg/password"
	"cdn-go/pkg/routepolicy"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"os"
	"path/filepath"
	"strings"
)

// Initialize seeds Go data once, serializes concurrent starts, and never resets an existing administrator.
// 首次初始化串行化，不重置已有账号、密码或角色授权。
func (r *AdminRepo) Initialize(ctx context.Context, registry *routepolicy.Registry, passwordPath string) (key []byte, err error) {
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT pg_advisory_xact_lock(721042981)")
		if err != nil {
			return err
		}
		if err = rows.Close(); err != nil {
			return err
		}
		marker, err := tx.Setting.Query().Where(setting.KeyEQ("seller-session-key-v1")).Only(ctx)
		if ent.IsNotFound(err) {
			raw := make([]byte, 32)
			if _, err = rand.Read(raw); err != nil {
				return err
			}
			defer clear(raw)
			marker, err = tx.Setting.Create().SetKey("seller-session-key-v1").SetPublicValue(map[string]interface{}{}).Save(ctx)
			if err != nil {
				return err
			}
			cipher, err := r.data.secrets.Encrypt(biz.SecretRef{Purpose: biz.SettingSecret, ID: marker.ID}, raw)
			if err != nil {
				return err
			}
			marker, err = marker.Update().SetSecretCiphertext(cipher).Save(ctx)
			if err != nil {
				return err
			}
			codes := map[string]bool{}
			for _, route := range registry.Routes() {
				for _, code := range route.PermissionCodes() {
					codes[code] = true
				}
			}
			points := map[string]uint64{}
			for code := range codes {
				p, err := tx.Permission.Create().SetCode(code).SetName(code).Save(ctx)
				if err != nil {
					return err
				}
				points[code] = p.ID
			}
			for _, code := range []string{"super_admin", "cdn_operator", "cdn_finance", "cdn_viewer"} {
				role, err := tx.Role.Create().SetCode(code).SetName(code).Save(ctx)
				if err != nil {
					return err
				}
				for point, id := range points {
					grant := code == "super_admin" || (strings.HasPrefix(point, "cdn:") && ((code == "cdn_operator" && !strings.Contains(point, "_permission:")) || (code == "cdn_viewer" && (strings.HasSuffix(point, ":read") || strings.HasSuffix(point, ":session"))) || (code == "cdn_finance" && (strings.HasPrefix(point, "cdn:license_account:") || point == "cdn:license_overview:read"))))
					if grant {
						if err = tx.RolePermission.Create().SetRoleID(role.ID).SetPermissionID(id).Exec(ctx); err != nil {
							return err
						}
					}
				}
				if code == "super_admin" {
					pass, err := initialPassword(passwordPath)
					if err != nil {
						return err
					}
					defer clear(pass)
					hash, err := bcrypt.GenerateFromPassword(pass, bcrypt.DefaultCost)
					if err != nil {
						return err
					}
					a, err := tx.Account.Create().SetKind(account.KindSELLER).SetUsername("admin").SetPasswordHash(string(hash)).SetMustChangePassword(true).Save(ctx)
					if err != nil {
						return err
					}
					if err = tx.AccountRole.Create().SetAccountID(a.ID).SetRoleID(role.ID).Exec(ctx); err != nil {
						return err
					}
				}
			}
		} else if err != nil {
			return err
		}
		if marker.SecretCiphertext == nil {
			return fmt.Errorf("license session key is missing")
		}
		key, err = r.data.secrets.Decrypt(biz.SecretRef{Purpose: biz.SettingSecret, ID: marker.ID}, *marker.SecretCiphertext)
		return err
	})
	if err != nil {
		return nil, err
	}
	return key, nil
}
func initialPassword(path string) (_ []byte, err error) {
	if path == "" {
		return nil, fmt.Errorf("initial administrator file path required")
	}
	if info, e := os.Lstat(path); e == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 256 {
			return nil, fmt.Errorf("initial administrator file must be 0600 regular file")
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		b = []byte(strings.TrimSpace(string(b)))
		if len(b) > 72 || password.ValidateComplexity(string(b), password.DefaultMinLen) != nil {
			return nil, fmt.Errorf("initial administrator file contains an invalid password")
		}
		return b, nil
	} else if !errors.Is(e, os.ErrNotExist) {
		return nil, e
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	random := make([]byte, 24)
	if _, err = rand.Read(random); err != nil {
		return nil, err
	}
	pass := []byte("Aa1!" + base64.RawURLEncoding.EncodeToString(random))
	clear(random)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if _, err = f.Write(append(append([]byte{}, pass...), '\n')); err != nil {
		return nil, err
	}
	if err = f.Sync(); err != nil {
		return nil, err
	}
	return pass, nil
}
