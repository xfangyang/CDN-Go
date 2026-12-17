package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/secretrotation"
	appViewer "cdn-go/pkg/entgo/viewer"
	"github.com/redis/go-redis/v9"
)

// Identifiers and AAD expressions are a closed inventory, never request input. / M2-08 各秘密用途及归属与原写入口一致。
type secretScope struct{ name, table, column, aad string }

func (s secretScope) primaryKey() string {
	if s.name == "config_blob" {
		return "sha256"
	}
	return "id"
}

var masterSecretScopes = []secretScope{
	{"totp", "sys_user_mfa_factors", "secret_hash", "'master:totp:' || COALESCE(CAST(tenant_id AS text),'0') || ':' || CAST(user_id AS text)"},
	{"channel_smtp", "sys_notification_channels", "smtp_password", "'master:notification-channel:' || CAST(id AS text) || ':smtp'"},
	{"channel_webhook", "sys_notification_channels", "webhook_secret", "'master:notification-channel:' || CAST(id AS text) || ':webhook'"},
	{"channel_url", "sys_notification_channels", "webhook_url", "'master:notification-channel:' || CAST(id AS text) || ':url'"},
	{"settings", "cdn_setting", "secret_ciphertext", "CASE WHEN section = 'mail' AND key = 'smtp' THEN 'master:settings:mail:smtp:password' ELSE 'master:settings:' || section || ':secret' END"},
	{"license_instance", "cdn_license_runtime", "credential_ciphertext", "'master:license-instance:' || deployment_id"},
	{"outbox", "cdn_outbox", "payload_ciphertext", "CASE WHEN type = 'MAIL' THEN 'master:mail-outbox:' ELSE 'master:system-outbox:' END || event_key"},
	{"node_agent", "cdn_node_agent", "credential_ciphertext", "'master:node-agent:' || CAST(node_id AS text)"},
	{"node_task_result", "cdn_node_task", "result_ciphertext", "'master:node-task-result:' || CAST(node_id AS text) || ':' || CAST(id AS text)"},
	{"config_blob", "cdn_config_blob", "content_ciphertext", "'master:config-blob:' || sha256"},
	{"config_keys", "cdn_node_config_state", "keys_ciphertext", "'master:config-keys:' || CAST(node_id AS text)"},
	{"config_result", "cdn_node_config_version", "result_ciphertext", "'master:config-result:' || CAST(node_id AS text) || ':' || CAST(version AS text)"},
	{"node_es_key", "cdn_node_es_key", "credential_ciphertext", "'master:node-es-key:' || CAST(node_id AS text) || ':' || CAST(generation AS text)"},
	{"dns_account", "cdn_dns_account", "credentials_ciphertext", "'master:dns-account:' || CAST(id AS text) || ':credentials'"},
	{"monitor_point", "cdn_monitor_point", "credential_ciphertext", "'master:monitor-point:' || CAST(id AS text) || ':credential'"},
	{"cc_filter", "cdn_cc_filter", "secret_ciphertext", "'master:cc-filter:' || CAST(id AS text) || ':secret'"},
	{"site_cc", "cdn_site", "cc_key_ciphertext", "'master:site-cc:' || CAST(id AS text) || ':key'"},
}

type SecretRotationRepo struct {
	client *ent.Client
	redis  *redis.Client
	driver string
}

func NewSecretRotationRepo(client *ent.Client, cache *redis.Client, driver string) *SecretRotationRepo {
	return &SecretRotationRepo{client: client, redis: cache, driver: driver}
}

func rotationProgress(row *ent.SecretRotation) biz.RotationProgress {
	return biz.RotationProgress{TargetKeyID: row.TargetKeyID, Scope: row.Scope, Cursor: row.Cursor, CursorKey: row.CursorKey, Scanned: row.Scanned, Rewritten: row.Rewritten, Verifying: row.Verifying, Complete: row.Status == secretrotation.StatusCOMPLETE}
}

func (r *SecretRotationRepo) Status(ctx context.Context) (biz.RotationProgress, error) {
	row, err := r.client.SecretRotation.Get(appViewer.NewSystemViewerContext(ctx), 1)
	if ent.IsNotFound(err) {
		return biz.RotationProgress{}, nil
	}
	if err != nil {
		return biz.RotationProgress{}, fmt.Errorf("read secret rotation progress: %w", err)
	}
	return rotationProgress(row), nil
}

func (r *SecretRotationRepo) Batch(ctx context.Context, target string, size int, transform func(biz.SecretRecord) (string, error)) (p biz.RotationProgress, err error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return p, err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if err = tx.SecretRotation.CreateBulk(tx.SecretRotation.Create().SetID(1).SetTargetKeyID(target)).OnConflictColumns(secretrotation.FieldID).DoNothing().Exec(ctx); err != nil {
		return p, err
	}
	query := tx.SecretRotation.Query().Where(secretrotation.IDEQ(1))
	if r.driver == "postgres" {
		query.ForUpdate()
	}
	row, err := query.Only(ctx)
	if err != nil {
		return p, err
	}
	// An explicit later invocation audits again, including rows inserted since completion.
	if row.TargetKeyID == target && row.Status == secretrotation.StatusCOMPLETE {
		row, err = tx.SecretRotation.UpdateOne(row).SetScope(0).SetCursor(0).SetCursorKey("").SetScanned(0).SetRewritten(0).SetVerifying(true).SetStatus(secretrotation.StatusRUNNING).AddRevision(1).Save(ctx)
		if err != nil {
			return p, err
		}
	}
	if row.TargetKeyID != target {
		if row.Status != secretrotation.StatusCOMPLETE {
			return p, &biz.SecretMetadataError{Scope: "progress", ID: 1, Code: "TARGET_MISMATCH"}
		}
		row, err = tx.SecretRotation.UpdateOne(row).SetTargetKeyID(target).SetScope(0).SetCursor(0).SetCursorKey("").SetScanned(0).SetRewritten(0).SetVerifying(false).SetStatus(secretrotation.StatusRUNNING).AddRevision(1).Save(ctx)
		if err != nil {
			return p, err
		}
	}
	p = rotationProgress(row)
	if !p.Complete {
		var count, rewritten uint64
		var next uint64
		var nextKey string
		var exhausted bool
		// Scope 7 was Redis in M2-08; keep its persisted meaning across upgrades.
		const cacheScope = uint32(7)
		if p.Scope <= uint32(len(masterSecretScopes)) && p.Scope != cacheScope {
			index := p.Scope
			if index > cacheScope {
				index--
			}
			scope := masterSecretScopes[index]
			var records []biz.SecretRecord
			records, err = readSecretBatchKey(ctx, tx.Client(), scope, p.Cursor, p.CursorKey, size)
			if err != nil {
				return p, err
			}
			for _, record := range records {
				sealed, e := transform(record)
				if e != nil {
					return p, e
				}
				if sealed != record.Ciphertext {
					statement := fmt.Sprintf("UPDATE %s SET %s=$1 WHERE %s=$2 AND %s=$3 AND (%s)=$4", scope.table, scope.column, scope.primaryKey(), scope.column, scope.aad)
					var identity any = record.ID
					if scope.primaryKey() == "sha256" {
						identity = record.Key
					}
					result, e := tx.Client().ExecContext(ctx, statement, sealed, identity, record.Ciphertext, record.AAD)
					if e != nil {
						return p, secretStorageError(record, "WRITE_FAILED", e)
					}
					n, e := result.RowsAffected()
					if e != nil {
						return p, secretStorageError(record, "WRITE_FAILED", e)
					}
					if n != 1 {
						return p, &biz.SecretMetadataError{Scope: scope.name, ID: record.ID, Key: record.Key, Code: "CAS_CONFLICT"}
					}
					rewritten++
				}
				next = record.ID
				nextKey = record.Key
				count++
			}
			exhausted = len(records) < size
		} else if p.Scope == cacheScope {
			count, rewritten, next, err = r.cacheBatch(ctx, p.Cursor, int64(size), transform)
			if err != nil {
				return p, err
			}
			exhausted = next == 0
		} else {
			return p, &biz.SecretMetadataError{Scope: "progress", ID: 1, Code: "INVALID_SCOPE"}
		}
		p.Cursor = next
		p.CursorKey = nextKey
		p.Scanned += count
		p.Rewritten += rewritten
		if p.Verifying && rewritten != 0 {
			p.Verifying, p.Scope, p.Cursor = false, 0, 0
			p.CursorKey = ""
		} else if exhausted {
			p.Scope++
			p.Cursor = 0
			p.CursorKey = ""
			if p.Scope > uint32(len(masterSecretScopes)) {
				if p.Verifying {
					p.Complete = true
				} else {
					p.Verifying, p.Scope = true, 0
				}
			}
		}
		status := secretrotation.StatusRUNNING
		if p.Complete {
			status = secretrotation.StatusCOMPLETE
		}
		if err = tx.SecretRotation.UpdateOne(row).SetScope(p.Scope).SetCursor(p.Cursor).SetCursorKey(p.CursorKey).SetScanned(p.Scanned).SetRewritten(p.Rewritten).SetVerifying(p.Verifying).SetStatus(status).AddRevision(1).Exec(ctx); err != nil {
			return p, err
		}
	}
	if err = tx.Commit(); err != nil {
		return p, err
	}
	committed = true
	return p, nil
}

// readSecretBatch preserves numeric scope callers; content-addressed records use a separate persisted text cursor.
func readSecretBatch(ctx context.Context, client *ent.Client, scope secretScope, after uint64, size int) ([]biz.SecretRecord, error) {
	return readSecretBatchKey(ctx, client, scope, after, "", size)
}
func readSecretBatchKey(ctx context.Context, client *ent.Client, scope secretScope, after uint64, afterKey string, size int) (result []biz.SecretRecord, err error) {
	key := scope.primaryKey()
	var cursor any = after
	if key == "sha256" {
		cursor = afterKey
	}
	statement := fmt.Sprintf("SELECT %s,%s,(%s) FROM %s WHERE %s>$1 AND %s IS NOT NULL ORDER BY %s LIMIT $2", key, scope.column, scope.aad, scope.table, key, scope.column, key)
	rows, err := client.QueryContext(ctx, statement, cursor, size)
	if err != nil {
		return nil, secretStorageError(biz.SecretRecord{Scope: scope.name}, "READ_FAILED", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		record := biz.SecretRecord{Scope: scope.name}
		var identity any = &record.ID
		if key == "sha256" {
			identity = &record.Key
		}
		if err = rows.Scan(identity, &record.Ciphertext, &record.AAD); err != nil {
			return nil, secretStorageError(record, "READ_FAILED", err)
		}
		result = append(result, record)
	}
	if err = rows.Err(); err != nil {
		return nil, secretStorageError(biz.SecretRecord{Scope: scope.name}, "READ_FAILED", err)
	}
	return result, nil
}

// Redis CAS preserves the existing TTL and never recreates an expired/consumed ticket. / M2-08 缓存中的待绑定 TOTP 也参与轮换。
var rotateEnrollCAS = redis.NewScript(`if redis.call('GET',KEYS[1]) ~= ARGV[1] then return 0 end redis.call('SET',KEYS[1],ARGV[2],'KEEPTTL') return 1`)

func (r *SecretRotationRepo) cacheBatch(ctx context.Context, cursor uint64, size int64, transform func(biz.SecretRecord) (string, error)) (count, rewritten, next uint64, err error) {
	if r.redis == nil {
		return 0, 0, 0, nil
	}
	keys, next, err := r.redis.Scan(ctx, cursor, "mfa:enroll:*", size).Result()
	if err != nil {
		return 0, 0, 0, secretStorageError(biz.SecretRecord{Scope: "mfa_cache"}, "READ_FAILED", err)
	}
	for _, key := range keys {
		raw, e := r.redis.Get(ctx, key).Result()
		if errors.Is(e, redis.Nil) {
			continue
		}
		if e != nil {
			return 0, 0, 0, secretStorageError(biz.SecretRecord{Scope: "mfa_cache"}, "READ_FAILED", e)
		}
		var envelope MfaEnrollChallengeContext
		if json.Unmarshal([]byte(raw), &envelope) != nil || envelope.UserID == 0 {
			return 0, 0, 0, &biz.SecretMetadataError{Scope: "mfa_cache", Code: "INVALID_ENVELOPE"}
		}
		record := biz.SecretRecord{Scope: "mfa_cache", AAD: fmt.Sprintf("master:mfa-enroll:%s:%d:%d:%s", envelope.Audience, envelope.TenantID, envelope.UserID, strings.TrimPrefix(key, "mfa:enroll:")), Ciphertext: envelope.Secret}
		sealed, e := transform(record)
		if e != nil {
			return 0, 0, 0, e
		}
		if sealed != envelope.Secret {
			envelope.Secret = sealed
			updated, e := json.Marshal(envelope)
			if e != nil {
				return 0, 0, 0, e
			}
			changed, e := rotateEnrollCAS.Run(ctx, r.redis, []string{key}, raw, updated).Int()
			clear(updated)
			if e != nil {
				return 0, 0, 0, secretStorageError(record, "WRITE_FAILED", e)
			}
			if changed == 0 {
				if exists, e := r.redis.Exists(ctx, key).Result(); e != nil || exists != 0 {
					return 0, 0, 0, &biz.SecretMetadataError{Scope: "mfa_cache", Code: "CAS_CONFLICT"}
				}
			} else {
				rewritten++
			}
		}
		count++
	}
	return count, rewritten, next, nil
}

// ValidateStoredSecrets never converts old formats or extends cached ticket lifetimes. / M2-08 明文、未知钥或损坏密文阻止启动。
func (r *SecretRotationRepo) ValidateStoredSecrets(ctx context.Context, keys biz.SecretStore) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	validate := func(row biz.SecretRecord) (string, error) {
		if keys == nil {
			return "", &biz.SecretMetadataError{Scope: row.Scope, ID: row.ID, Key: row.Key, Code: "KEYRING_REQUIRED"}
		}
		plain, err := keys.Open(row.AAD, row.Ciphertext)
		clear(plain)
		if err != nil {
			return "", &biz.SecretMetadataError{Scope: row.Scope, ID: row.ID, Key: row.Key, Code: "INVALID_CIPHERTEXT"}
		}
		return row.Ciphertext, nil
	}
	for _, scope := range masterSecretScopes {
		var after uint64
		var afterKey string
		for {
			rows, err := readSecretBatchKey(ctx, r.client, scope, after, afterKey, 100)
			if err != nil {
				return err
			}
			for _, row := range rows {
				if _, err = validate(row); err != nil {
					return err
				}
				after = row.ID
				afterKey = row.Key
			}
			if len(rows) < 100 {
				break
			}
		}
	}
	var cursor uint64
	for {
		_, _, next, err := r.cacheBatch(ctx, cursor, 100, validate)
		if err != nil {
			return err
		}
		if next == 0 {
			return nil
		}
		cursor = next
	}
}

type secretStorageFailure struct {
	metadata *biz.SecretMetadataError
	cause    error
}

func (e *secretStorageFailure) Error() string { return e.metadata.Error() }
func (e *secretStorageFailure) Unwrap() error { return e.cause }
func secretStorageError(row biz.SecretRecord, code string, cause error) error {
	return &secretStorageFailure{metadata: &biz.SecretMetadataError{Scope: row.Scope, ID: row.ID, Key: row.Key, Code: code}, cause: cause}
}
