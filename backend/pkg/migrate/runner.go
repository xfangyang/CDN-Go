// Package migrate 原子执行嵌入的 PostgreSQL 迁移。 / Package migrate atomically applies embedded PostgreSQL migrations.
package migrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"time"
)

// ErrPending 表示启动前必须显式执行迁移。 / ErrPending requires an explicit migration before startup.
var ErrPending = errors.New("database has pending migrations; run migrate before starting the service")

// Service 显式指定数据库归属，不从连接串猜测。 / Service explicitly identifies database ownership.
type Service string

const (
	Master             Service = "cdn-master"
	License            Service = "cdn-license"
	DefaultLockTimeout         = 30 * time.Second
)

var ErrServiceIdentity = errors.New("migration history belongs to another service or has no verifiable identity")

type Options struct {
	Service     Service
	LockTimeout time.Duration
}

// Runner 保存已验证的服务身份和迁移快照。 / Retain verified service identity and an immutable migration snapshot.
type Runner struct {
	migrations   []migration
	service      Service
	historyTable string
	lockID       int64
	lockTimeout  time.Duration
}

func serviceLockID(service string) int64 {
	hash := sha256.Sum256([]byte("cdn-go/migrations/" + service))
	return int64(binary.BigEndian.Uint64(hash[:8]))
}

// New 在连接数据库前校验服务身份与迁移内容。 / Validate identity and migrations before connecting.
func New(source fs.FS, options Options) (*Runner, error) {
	var table string
	switch options.Service {
	case Master:
		table = "public.cdn_schema_migrations"
	case License:
		table = "public.lic_schema_migrations"
	default:
		return nil, fmt.Errorf("unknown migration service %q", options.Service)
	}
	if options.LockTimeout == 0 {
		options.LockTimeout = DefaultLockTimeout
	}
	if options.LockTimeout < time.Millisecond {
		return nil, fmt.Errorf("migration lock timeout must be at least 1ms")
	}
	migrations, err := load(source)
	if err != nil {
		return nil, err
	}
	return &Runner{migrations: migrations, service: options.Service, historyTable: table, lockID: serviceLockID(string(options.Service)), lockTimeout: options.LockTimeout}, nil
}

func (r *Runner) lock(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "SELECT set_config('lock_timeout', $1, true)", fmt.Sprintf("%dms", r.lockTimeout.Milliseconds())); err != nil {
		return err
	}
	wait, cancel := context.WithTimeout(ctx, r.lockTimeout)
	defer cancel()
	// 服务锁隔离历史；共同的归属锁序列化首次认领，防止两种服务同时认领空库。 / Service locks isolate history; the ownership lock serializes first claims of an empty database.
	for _, id := range []int64{r.lockID, serviceLockID("database-ownership")} {
		if _, err := tx.ExecContext(wait, "SELECT pg_advisory_xact_lock($1)", id); err != nil {
			return fmt.Errorf("lock migrations: %w", err)
		}
	}
	return nil
}

func (r *Runner) identity(ctx context.Context, tx *sql.Tx) (bool, error) {
	own := false
	for _, table := range []string{"public.cdn_schema_migrations", "public.lic_schema_migrations", "public.cdn_go_schema_migrations"} {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
			return false, err
		}
		if !exists {
			continue
		}
		if table != r.historyTable {
			return false, ErrServiceIdentity
		}
		own = true
	}
	if !own {
		var nonempty bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT FROM pg_tables WHERE schemaname='public')").Scan(&nonempty); err != nil {
			return false, err
		}
		if nonempty {
			return false, ErrServiceIdentity
		}
	}
	return own, nil
}

// Apply 在同一事务内执行所有待执行文件和历史记录。 / Apply commits all pending files and history records in one transaction.
func (r *Runner) Apply(ctx context.Context, db *sql.DB) (resultErr error) {
	if r == nil || db == nil {
		return fmt.Errorf("migration runner and database are required")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin migration transaction: %w", err)
	}
	defer rollback(tx, &resultErr)
	if err = r.lock(ctx, tx); err != nil {
		return err
	}
	if _, err = r.identity(ctx, tx); err != nil {
		return err
	}
	applied, err := r.history(ctx, tx)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS `+r.historyTable+` (
 position bigint PRIMARY KEY CHECK (position > 0),
 name text NOT NULL UNIQUE,
 checksum text NOT NULL,
 applied_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
 )`); err != nil {
		return fmt.Errorf("create migration history: %w", err)
	}
	for i := applied; i < len(r.migrations); i++ {
		migration := r.migrations[i]
		for number, statement := range migration.statements {
			if _, err = tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("apply migration %s statement %d: %w", migration.name, number+1, err)
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO "+r.historyTable+" (position,name,checksum) VALUES ($1,$2,$3)", i+1, migration.name, migration.checksum); err != nil {
			return fmt.Errorf("record migration %s: %w", migration.name, err)
		}
	}
	if _, err = r.history(ctx, tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit migrations: %w", err)
	}
	return nil
}

// Check 只读检查历史与待执行迁移，不创建或修改任何表。 / Check validates history and pending migrations without creating or changing tables.
func (r *Runner) Check(ctx context.Context, db *sql.DB) (resultErr error) {
	if r == nil || db == nil {
		return fmt.Errorf("migration runner and database are required")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return fmt.Errorf("begin migration inspection: %w", err)
	}
	defer rollback(tx, &resultErr)
	own, err := r.identity(ctx, tx)
	if err != nil {
		return err
	}
	if !own {
		return ErrPending
	}
	applied, err := r.history(ctx, tx)
	if err != nil {
		return err
	}
	if applied != len(r.migrations) {
		return fmt.Errorf("%w (%d pending)", ErrPending, len(r.migrations)-applied)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("finish migration inspection: %w", err)
	}
	return nil
}

func (r *Runner) history(ctx context.Context, tx *sql.Tx) (int, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", r.historyTable).Scan(&exists); err != nil {
		return 0, fmt.Errorf("inspect migration history: %w", err)
	}
	if !exists {
		return 0, nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT position,name,checksum FROM "+r.historyTable+" ORDER BY position")
	if err != nil {
		return 0, fmt.Errorf("read migration history: %w", err)
	}
	index := 0
	var validationErr error
	for rows.Next() {
		var position int64
		var name, checksum string
		if err = rows.Scan(&position, &name, &checksum); err != nil {
			validationErr = err
			break
		}
		if index >= len(r.migrations) || position != int64(index+1) || name != r.migrations[index].name || checksum != r.migrations[index].checksum {
			validationErr = fmt.Errorf("migration history is not a matching manifest prefix at position %d", position)
			break
		}
		index++
	}
	if err = errors.Join(validationErr, rows.Err(), rows.Close()); err != nil {
		return 0, fmt.Errorf("validate migration history: %w", err)
	}
	return index, nil
}

func rollback(tx *sql.Tx, result *error) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		*result = errors.Join(*result, fmt.Errorf("rollback migration transaction: %w", err))
	}
}
