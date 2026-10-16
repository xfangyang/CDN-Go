package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
	"math/big"
	"net"
	"strconv"
)

const testOnlyStorePassword = "TestOnly-Store1!"

// Only disposable fixture data; browser actions still use real store authentication and authorization.
// 准备 A/B 客户、配置和公开测试商品，不在产品代码中注入默认商业数据。
func seedLicenseBrowserStore(ctx context.Context, dsn, smtpAddr string) (err error) {
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close(context.Background())) }()
	_, port, err := net.SplitHostPort(smtpAddr)
	if err != nil {
		return err
	}
	smtpPort, err := strconv.Atoi(port)
	if err != nil {
		return err
	}
	settings, err := json.Marshal(map[string]any{"title": "TEST ONLY License Store", "description": "TEST ONLY public catalog", "installationGuide": "TEST ONLY installation instructions. Select a signed trial release in the downloads page; these inert browser fixtures do not install software.", "smtpHost": "127.0.0.1", "smtpPort": smtpPort, "smtpFrom": "test-only-sender@example.invalid", "smtpTlsMode": "NONE"})
	if err != nil {
		return err
	}
	if _, err = db.Exec(ctx, `INSERT INTO lic_settings(key,public_value,revision,created_at,updated_at) VALUES('store-settings-v1',$1,1,now(),now())`, settings); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(testOnlyStorePassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	customers := make(map[string]uint64)
	for _, email := range []string{"test-only-store-a@example.invalid", "test-only-store-b@example.invalid", "test-only-store-move@example.invalid", "test-only-store-unbound@example.invalid", "test-only-store-download@example.invalid", "test-only-store-nav@example.invalid"} {
		var customerID, accountID uint64
		if err = db.QueryRow(ctx, `INSERT INTO lic_customers(name,email,notes,revision,created_at,updated_at) VALUES($1,$1,'TEST ONLY',1,now(),now()) RETURNING id`, email).Scan(&customerID); err != nil {
			return err
		}
		if err = db.QueryRow(ctx, `INSERT INTO lic_accounts(kind,username,password_hash,enabled,must_change_password,revision,created_at,updated_at) VALUES('STORE',$1,$2,true,false,1,now(),now()) RETURNING id`, email, string(hash)).Scan(&accountID); err != nil {
			return err
		}
		if _, err = db.Exec(ctx, `INSERT INTO lic_store_accounts(email,email_verified_at,account_id,customer_id,created_at,updated_at) VALUES($1,now(),$2,$3,now(),now())`, email, accountID, customerID); err != nil {
			return err
		}
		if _, err = db.Exec(ctx, `INSERT INTO lic_account_roles(account_id,role_id,created_at,updated_at) SELECT $1,id,now(),now() FROM lic_roles WHERE code='license_customer'`, accountID); err != nil {
			return err
		}
		customers[email] = customerID
	}
	var template uint64
	if err = db.QueryRow(ctx, `INSERT INTO lic_templates(name,duration_days,node_limit,grace_days,offline_lease_hours,features,enabled,revision,created_at,updated_at) VALUES('TEST ONLY store template',30,5,7,72,'["waf"]',true,1,now(),now()) RETURNING id`).Scan(&template); err != nil {
		return err
	}
	for _, email := range []string{"test-only-store-move@example.invalid", "test-only-store-unbound@example.invalid", "test-only-store-download@example.invalid"} {
		var licenseID uint64
		if err = db.QueryRow(ctx, `INSERT INTO lic_licenses(customer_id,template_id,status,duration_days,node_limit,grace_days,offline_lease_hours,features,binding_generation,revision,created_at,updated_at) VALUES($1,$2,'ACTIVE',30,5,7,72,'["waf"]',0,1,now(),now()) RETURNING id`, customers[email], template).Scan(&licenseID); err != nil {
			return err
		}
		if email == "test-only-store-move@example.invalid" {
			h := sha256.Sum256([]byte("TESTONLYM106INITIAL00001")) // TEST ONLY disposable activation, never used outside this fixture.
			if _, err = db.Exec(ctx, `INSERT INTO lic_activation_codes(license_id,purpose,code_hash,generation,expires_at,created_at,updated_at) VALUES($1,'INITIAL',$2,1,now()+interval '1 hour',now(),now())`, licenseID, hex.EncodeToString(h[:])); err != nil {
				return err
			}
		}
		if email == "test-only-store-download@example.invalid" {
			h := sha256.Sum256([]byte("TESTONLYM107DOWNLOAD0001")) // TEST ONLY separate browser download account/code.
			if _, err = db.Exec(ctx, `INSERT INTO lic_activation_codes(license_id,purpose,code_hash,generation,expires_at,created_at,updated_at) VALUES($1,'INITIAL',$2,1,now()+interval '1 hour',now(),now())`, licenseID, hex.EncodeToString(h[:])); err != nil {
				return err
			}
		}
	}
	if _, err = db.Exec(ctx, `INSERT INTO lic_store_packages(name,price,currency,enabled,template_id,revision,created_at,updated_at) VALUES('TEST ONLY store package',10.123456,'USDT',true,$1,1,now(),now())`, template); err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO lic_payment_wallets(name,currency,network,address,enabled,revision,created_at,updated_at) VALUES('TEST ONLY payment wallet','USDT','TRC20',$1,true,1,now(),now())`, testOnlyPublicWallet())
	return err
}
func testOnlyPublicWallet() string {
	h := sha256.Sum256([]byte("TEST ONLY public payment address, no private key"))
	raw := append([]byte{0x41}, h[:20]...)
	sum := sha256.Sum256(raw)
	sum = sha256.Sum256(sum[:])
	n := new(big.Int).SetBytes(append(raw, sum[:4]...))
	var result []byte
	alphabet := "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	for n.Sign() > 0 {
		var remainder big.Int
		n.QuoRem(n, big.NewInt(58), &remainder)
		result = append(result, alphabet[remainder.Int64()])
	}
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	return string(result)
}
