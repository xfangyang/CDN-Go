package main

import (
	"cdn-go/pkg/crypto"
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
	"strings"
)

// Test-only existing identities in a disposable database; new registration uses real APIs.
func seedMasterBrowserAccounts(ctx context.Context, dsn string, keys *crypto.Keyring) (err error) {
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
		{"m202-recovery", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m202-profile", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m206-customer", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m207-overview-a", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m207-overview-b", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m509-finance-owner", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m509-finance-other", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m203-operator", "ADMIN", "cdn_operator", "NORMAL", false},
		{"m203-finance", "ADMIN", "cdn_finance", "NORMAL", false},
		{"m203-viewer", "ADMIN", "cdn_viewer", "NORMAL", false},
		{"m204-subscriptions", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m204-messages-a", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m204-messages-b", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m204-verified", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m205-logs-a", "CUSTOMER", "cdn_customer", "NORMAL", false},
		{"m205-logs-b", "CUSTOMER", "cdn_customer", "NORMAL", false},
	} {
		financeFixture := strings.HasPrefix(fixture.username, "m509-finance-")
		if financeFixture && connection.Config().Database != "cdn_go_e2e_scoped_monitor" {
			continue
		}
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
		if financeFixture || fixture.username == "m202-recovery" || fixture.username == "m202-profile" || strings.HasPrefix(fixture.username, "m204-") || strings.HasPrefix(fixture.username, "m205-") || strings.HasPrefix(fixture.username, "m206-") || strings.HasPrefix(fixture.username, "m207-") {
			verified := fixture.username == "m202-recovery" || fixture.username == "m204-verified"
			email := fixture.username + "@example.invalid"
			if _, err = tx.Exec(ctx, `UPDATE sys_users SET email=$1 WHERE id=$2`, email, userID); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO cdn_customer_profile(user_id,user_group_id,status,remark,revision,created_at,updated_at,email_verified_at) SELECT $1,id,'ACTIVE','',1,now(),now(),CASE WHEN $2 THEN now()-interval '1 day' ELSE NULL END FROM cdn_user_group WHERE is_default`, userID, verified); err != nil {
				return err
			}
			if verified {
				if _, err = tx.Exec(ctx, `INSERT INTO sys_user_credentials(tenant_id,user_id,identity_type,identifier,credential_type,credential,status,is_primary) VALUES(0,$1,'EMAIL',$2,'CUSTOM','verified-email-alias','ENABLED',false)`, userID, email); err != nil {
					return err
				}
			}
		}
	}
	for _, state := range []string{"PENDING", "RETRY", "SUCCEEDED"} {
		key := "test-only-m205-" + strings.ToLower(state)
		sealed, sealErr := keys.Seal("master:mail-outbox:"+key, []byte("TEST ONLY future payload, never executed"))
		if sealErr != nil {
			return sealErr
		}
		var id uint64
		if err = tx.QueryRow(ctx, `INSERT INTO cdn_outbox(type,event_key,payload_ciphertext,status,attempts,next_attempt_at,last_error,revision,created_at,updated_at) VALUES ('MAIL',$1,$3,$2,0,now()+interval '30 days','',1,now(),now()) RETURNING id`, key, state, sealed).Scan(&id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO cdn_system_task(id,outbox_id,idempotency_key,name,type,resource_type,resource_id,depends_on,priority,created_at,updated_at) VALUES ($1,$1,$2,$3,'MAIL','test-only',$4,'[]',5,now(),now())`, id, key, "M2-05 Test-only "+state, fmt.Sprint(id)); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
