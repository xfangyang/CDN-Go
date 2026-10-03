// Package migrate 原子执行嵌入的 PostgreSQL 迁移。 / Package migrate atomically applies embedded PostgreSQL migrations.
package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
)

// ErrPending 表示启动前必须显式执行迁移。 / ErrPending requires an explicit migration before startup.
var ErrPending = errors.New("database has pending migrations; run migrate before starting the service")

const historyTable = "public.cdn_go_schema_migrations"

// 独立数据库各自持有此事务锁；与业务锁使用不同常量。 / Each database holds this transaction lock independently of business locks.
const lockID int64 = 0x43444e4d494752

// Runner 保存已验证的嵌入迁移快照，可并发复用。 / Runner retains a validated immutable migration snapshot and is safe to reuse concurrently.
type Runner struct{ migrations []migration }

// New 在连接数据库前校验所有迁移内容。 / New validates every migration before connecting to the database.
func New(source fs.FS) (*Runner, error) {
	migrations, err := load(source)
	if err != nil {
		return nil, err
	}
	return &Runner{migrations: migrations}, nil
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
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", lockID); err != nil {
		return fmt.Errorf("lock migrations: %w", err)
	}
	applied, err := r.history(ctx, tx)
	if err != nil {
		return err
	}
	if applied == len(r.migrations) {
		if err = tx.Commit(); err != nil {
			return fmt.Errorf("commit migration check: %w", err)
		}
		return nil
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS public.cdn_go_schema_migrations (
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
		if _, err = tx.ExecContext(ctx, "INSERT INTO "+historyTable+" (position,name,checksum) VALUES ($1,$2,$3)", i+1, migration.name, migration.checksum); err != nil {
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
	if err := tx.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", historyTable).Scan(&exists); err != nil {
		return 0, fmt.Errorf("inspect migration history: %w", err)
	}
	if !exists {
		return 0, nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT position,name,checksum FROM "+historyTable+" ORDER BY position")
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
