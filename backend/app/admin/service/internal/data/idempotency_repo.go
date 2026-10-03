package data

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"cdn-go/app/admin/service/internal/data/ent"
	record "cdn-go/app/admin/service/internal/data/ent/idempotencyrecord"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/pkg/idempotency"
)

// IdempotencyRepo 绑定现有 PostgreSQL 事务，生命周期不超过该事务。 / IdempotencyRepo binds to an existing PostgreSQL transaction for its lifetime.
type IdempotencyRepo struct {
	tx     *ent.Tx
	claims map[idempotency.Scope][32]byte
}

func NewIdempotencyRepo(tx *ent.Tx) (*IdempotencyRepo, error) {
	if tx == nil {
		return nil, fmt.Errorf("idempotency requires an existing transaction")
	}
	return &IdempotencyRepo{tx: tx, claims: make(map[idempotency.Scope][32]byte)}, nil
}

// Claim 只重放已提交的记录；同一仓储实例不重放本事务刚写入的结果。 / Claim replays committed records, never a result just written through this transaction-bound instance.
func (r *IdempotencyRepo) Claim(ctx context.Context, scope idempotency.Scope, fingerprint [32]byte, now time.Time) (result *idempotency.Record, err error) {
	if previous, claimed := r.claims[scope]; claimed {
		if previous != fingerprint {
			return nil, idempotency.ErrConflict
		}
		return nil, idempotency.ErrInProgress
	}
	if err = r.requireReadCommitted(ctx); err != nil {
		return nil, err
	}
	existing, err := r.find(ctx, scope, fingerprint, now)
	if err != nil || existing != nil {
		return existing, err
	}
	// 保存点使竞争失败者立即释放其指纹锁，不影响外层业务事务。 / The savepoint releases a losing contender's fingerprint lock without rolling back the business transaction.
	const savepoint = "cdn_idempotency_claim"
	if _, err = r.tx.ExecContext(ctx, "SAVEPOINT "+savepoint); err != nil {
		return nil, fmt.Errorf("create idempotency savepoint: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_, rollbackErr := r.tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+savepoint)
			err = errors.Join(err, rollbackErr)
		}
		_, releaseErr := r.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+savepoint)
		err = errors.Join(err, releaseErr)
	}()
	scopeHash, requestHash := lockHashes(scope, fingerprint)
	// bigint 和双 int advisory key 属于不同锁空间，避免两类锁相互重入。 / Bigint and two-int advisory keys use disjoint lock spaces, preventing cross-purpose reentrancy.
	acquired, err := r.lock(ctx, "SELECT pg_try_advisory_xact_lock($1::bigint)", int64(binary.BigEndian.Uint64(requestHash[:8])))
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, idempotency.ErrInProgress
	}
	acquired, err = r.lock(ctx, "SELECT pg_try_advisory_xact_lock($1::integer, $2::integer)", int32(binary.BigEndian.Uint32(scopeHash[:4])), int32(binary.BigEndian.Uint32(scopeHash[4:8])))
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, idempotency.ErrConflict
	}
	// 获取锁后重新读取，覆盖初次读取与竞争事务提交之间的窗口。 / Read again after locking to cover a competing commit after the initial read.
	existing, err = r.find(ctx, scope, fingerprint, now)
	if err != nil || existing != nil {
		return existing, err
	}
	_, err = r.tx.IdempotencyRecord.Delete().Where(scopePredicates(scope)...).Exec(ctx)
	if err != nil {
		return nil, fmt.Errorf("replace expired idempotency record: %w", err)
	}
	r.claims[scope] = fingerprint
	keep = true
	return nil, nil
}

func (r *IdempotencyRepo) Save(ctx context.Context, scope idempotency.Scope, fingerprint [32]byte, result []byte, completed, expires time.Time) error {
	if previous, claimed := r.claims[scope]; !claimed || previous != fingerprint {
		return fmt.Errorf("idempotency result requires a matching transaction claim")
	}
	writer, err := r.transactionID(ctx)
	if err != nil {
		return err
	}
	_, err = r.tx.IdempotencyRecord.Create().
		SetService(scope.Service).SetIdentityKind(scope.Identity.Kind).SetIdentityID(scope.Identity.ID).
		SetKeyHash(keyHash(scope.Key)).SetFingerprint(hex.EncodeToString(fingerprint[:])).
		SetResult(result).SetWriterXid(writer).SetCreatedAt(completed.UTC()).SetUpdatedAt(completed.UTC()).SetExpiresAt(expires.UTC()).Save(ctx)
	if err != nil {
		return fmt.Errorf("save idempotency result: %w", err)
	}
	return nil
}

func (r *IdempotencyRepo) find(ctx context.Context, scope idempotency.Scope, requested [32]byte, now time.Time) (*idempotency.Record, error) {
	entity, err := r.tx.IdempotencyRecord.Query().Where(scopePredicates(scope)...).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read idempotency record: %w", err)
	}
	if !now.Before(entity.ExpiresAt) {
		return nil, nil
	}
	fingerprint, err := hex.DecodeString(entity.Fingerprint)
	if err != nil || len(fingerprint) != sha256.Size {
		return nil, fmt.Errorf("invalid stored idempotency fingerprint")
	}
	writer, err := r.transactionID(ctx)
	if err != nil {
		return nil, err
	}
	if entity.WriterXid == writer {
		if [32]byte(fingerprint) != requested {
			return nil, idempotency.ErrConflict
		}
		return nil, idempotency.ErrInProgress
	}
	return &idempotency.Record{Fingerprint: [32]byte(fingerprint), Result: entity.Result, ExpiresAt: entity.ExpiresAt}, nil
}

func scopePredicates(scope idempotency.Scope) []predicate.IdempotencyRecord {
	return []predicate.IdempotencyRecord{record.ServiceEQ(scope.Service), record.IdentityKindEQ(scope.Identity.Kind), record.IdentityIDEQ(scope.Identity.ID), record.KeyHashEQ(keyHash(scope.Key))}
}

func keyHash(key string) string {
	hash := sha256.Sum256([]byte(key))
	return hex.EncodeToString(hash[:])
}

func lockHashes(scope idempotency.Scope, fingerprint [32]byte) ([32]byte, [32]byte) {
	input := []byte("cdn-go/idempotency/scope/v1")
	input = binary.BigEndian.AppendUint64(input, uint64(len(scope.Service)))
	input = append(input, scope.Service...)
	input = binary.BigEndian.AppendUint64(input, uint64(len(scope.Identity.Kind)))
	input = append(input, scope.Identity.Kind...)
	input = binary.BigEndian.AppendUint64(input, scope.Identity.ID)
	input = append(input, scope.Key...)
	scopeHash := sha256.Sum256(input)
	requestInput := append([]byte("cdn-go/idempotency/request/v1"), scopeHash[:]...)
	requestInput = append(requestInput, fingerprint[:]...)
	return scopeHash, sha256.Sum256(requestInput)
}

func (r *IdempotencyRepo) lock(ctx context.Context, query string, args ...any) (acquired bool, err error) {
	rows, err := r.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("acquire idempotency lock: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if !rows.Next() {
		return false, errors.Join(fmt.Errorf("missing idempotency lock result"), rows.Err())
	}
	if err = rows.Scan(&acquired); err != nil {
		return false, err
	}
	return acquired, rows.Err()
}

func (r *IdempotencyRepo) requireReadCommitted(ctx context.Context) (err error) {
	rows, err := r.tx.QueryContext(ctx, "SELECT current_setting('transaction_isolation')")
	if err != nil {
		return fmt.Errorf("idempotency requires PostgreSQL: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var isolation string
	if !rows.Next() {
		return errors.Join(fmt.Errorf("missing transaction isolation"), rows.Err())
	}
	if err = rows.Scan(&isolation); err != nil {
		return err
	}
	if isolation != "read committed" {
		return fmt.Errorf("idempotency requires read committed isolation")
	}
	return rows.Err()
}

// 保存顶层事务 ID，防止同事务新建仓储时误重放未提交结果。 / A top-level transaction ID prevents replaying uncommitted results after rebinding a repository.
func (r *IdempotencyRepo) transactionID(ctx context.Context) (id string, err error) {
	rows, err := r.tx.QueryContext(ctx, "SELECT pg_current_xact_id()::text")
	if err != nil {
		return "", fmt.Errorf("read idempotency transaction ID: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if !rows.Next() {
		return "", errors.Join(fmt.Errorf("missing transaction ID"), rows.Err())
	}
	if err = rows.Scan(&id); err != nil {
		return "", err
	}
	return id, rows.Err()
}
