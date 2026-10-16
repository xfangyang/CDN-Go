package main

import (
	keycrypto "cdn-go/pkg/crypto"
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const testOnlySellerPassword = "TestOnly-Seller1!"
const testOnlySellerTOTP = "JBSWY3DPEHPK3PXP"

// Privileged fixture data in the disposable license DB, not a production bypass.
// 隔离测试库准备不同角色；所有浏览器登录仍走真实验证码、密码、TOTP 和会话。
func seedLicenseBrowserSellers(ctx context.Context, dsn string, key []byte) (err error) {
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() {
		if e := db.Close(context.Background()); e != nil && err == nil {
			err = e
		}
	}()
	hash, err := bcrypt.GenerateFromPassword([]byte(testOnlySellerPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	keys, err := keycrypto.NewKeyring("test-only", map[string][]byte{"test-only": key})
	if err != nil {
		return err
	}
	for _, entry := range []struct{ name, role string }{{"test-only-viewer", "cdn_viewer"}, {"test-only-operator", "cdn_operator"}, {"test-only-states", "super_admin"}, {"test-only-permissions", "super_admin"}, {"test-only-finance", "cdn_finance"}, {"test-only-commerce", "super_admin"}, {"test-only-release", "super_admin"}, {"test-only-journey", "super_admin"}, {"test-only-integration-states", "super_admin"}, {"test-only-navigation", "cdn_finance"}, {"test-only-auth-states", "cdn_viewer"}} {
		var id uint64
		err = db.QueryRow(ctx, `INSERT INTO lic_accounts(kind,username,password_hash,enabled,must_change_password,revision,created_at,updated_at) VALUES ('SELLER',$1,$2,true,false,1,now(),now()) RETURNING id`, entry.name, string(hash)).Scan(&id)
		if err != nil {
			return err
		}
		ciphertext, err := keys.Seal(fmt.Sprintf("cdn-go/license/account-totp/%d/v1", id), []byte(testOnlySellerTOTP))
		if err != nil {
			return err
		}
		if _, err = db.Exec(ctx, `UPDATE lic_accounts SET totp_ciphertext=$2 WHERE id=$1`, id, ciphertext); err != nil {
			return err
		}
		if _, err = db.Exec(ctx, `INSERT INTO lic_account_roles(account_id,role_id,created_at,updated_at) SELECT $1,id,now(),now() FROM lic_roles WHERE code=$2`, id, entry.role); err != nil {
			return err
		}
	}
	return nil
}
