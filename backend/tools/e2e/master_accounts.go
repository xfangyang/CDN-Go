package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// Test-only identities in a disposable database; production registration is M2-02.
func seedMasterBrowserAccounts(ctx context.Context, dsn string) (err error) {
	connection, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, connection.Close(context.Background())) }()
	tx, err := connection.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback(context.Background()))
		}
	}()
	hash, err := bcrypt.GenerateFromPassword([]byte(fakePassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	for _, fixture := range []struct {
		username, kind, role, status string
		initial                      bool
	}{
		{"m201-customer", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m201-password-user", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m201-initial-admin", "ADMIN", "super_admin", "NORMAL", true},
		{"m201-disabled", "CUSTOMER", "cdn_customer", "DISABLED", false},
	} {
		var userID uint32
		if err = tx.QueryRow(ctx, `INSERT INTO sys_users (username,nickname,user_type,tenant_id,status,created_at,updated_at) VALUES ($1,$1,$2,0,$3,now(),now()) RETURNING id`, fixture.username, fixture.kind, fixture.status).Scan(&userID); err != nil {
			return fmt.Errorf("seed isolated master identity: %w", err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO sys_user_credentials (tenant_id,user_id,identity_type,identifier,credential_type,credential,status,is_primary) VALUES (0,$1,'USERNAME',$2,'PASSWORD_HASH',$3,'ENABLED',true)`, userID, fixture.username, string(hash)); err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `INSERT INTO sys_user_roles (tenant_id,user_id,role_id,is_primary) SELECT 0,$1,id,true FROM sys_roles WHERE tenant_id=0 AND code=$2`, userID, fixture.role)
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return fmt.Errorf("missing isolated master role")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO cdn_account_security (user_id,must_change_password,version,created_at,updated_at) VALUES ($1,$2,1,now(),now())`, userID, fixture.initial); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
