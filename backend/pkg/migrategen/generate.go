// Package migrategen 在独立开发库生成版本化迁移。 / Package migrategen generates versioned migrations in an isolated development database.
package migrategen

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	atlasMigrate "ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect/sql/schema"
	_ "github.com/lib/pq"
)

// Options 定义开发时的生成目标。 / Options describe the development generation target.
type Options struct {
	Directory, Name string
	Check           bool
}

// Main 由各服务的开发命令传入其 Ent 表集合。 / Main receives each service’s own Ent tables.
func Main(service string, tables []*schema.Table) {
	var opts Options
	flag.StringVar(&opts.Directory, "dir", "app/"+service+"/service/migrations", "migration directory")
	flag.StringVar(&opts.Name, "name", "", "name for the next migration")
	flag.BoolVar(&opts.Check, "check", false, "check history and require no schema diff")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dsn := os.Getenv("CDN_MIGRATION_DEV_URL")
	if err := Run(ctx, opts, dsn, tables); err != nil {
		// 连接错误可能带 DSN；错误仍返回，但不打印凭据。 / Preserve failures while redacting connection credentials.
		message := err.Error()
		if dsn != "" {
			message = strings.ReplaceAll(message, dsn, "[development database]")
		}
		fmt.Fprintln(os.Stderr, message)
		os.Exit(1)
	}
}

// Run 保留历史、整份比较并仅追加 SQL。 / Run preserves history, compares the complete model, and only appends SQL.
func Run(ctx context.Context, opts Options, dsn string, tables []*schema.Table) (err error) {
	if len(tables) == 0 {
		return fmt.Errorf("migration generation requires non-empty service tables")
	}
	if err = validateDevURL(dsn); err != nil {
		return err
	}
	if err = waitPostgres(ctx, dsn); err != nil {
		return err
	}
	if (!opts.Check && !migrationName.MatchString(opts.Name)) || (opts.Check && opts.Name != "") {
		return fmt.Errorf("provide -name [a-z][a-z0-9_]* or -check")
	}
	if err = os.MkdirAll(opts.Directory, 0755); err != nil {
		return err
	}
	lockPath := opts.Directory + "/.migrategen.lock"
	lock, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("lock migration directory: %w", err)
	}
	if err = lock.Close(); err != nil {
		return errors.Join(err, os.Remove(lockPath))
	}
	defer func() { err = errors.Join(err, os.Remove(lockPath)) }()
	original, version, err := readHistory(opts.Directory)
	if err != nil {
		return err
	}
	if err = checkCommittedHistory(ctx, opts.Directory, original); err != nil {
		return err
	}
	if opts.Check && version == 1 {
		return fmt.Errorf("migration history is empty")
	}
	staging, err := os.MkdirTemp("", "cdn-go-migration-plan-*")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(staging)) }()
	for name, content := range original {
		if err = os.WriteFile(staging+"/"+name, content, 0644); err != nil {
			return err
		}
	}
	dir, err := atlasMigrate.NewLocalDir(staging)
	if err != nil {
		return err
	}
	name := opts.Name
	if opts.Check {
		name = "schema_check"
	}
	// 只重放已校验历史；完整 Ent Tables 是唯一目标模型。 / Replay validated history and use the complete Ent table set as the sole target schema.
	err = schema.Diff(ctx, dsn, name, tables,
		schema.WithDir(dir), schema.WithMigrationMode(schema.ModeReplay),
		schema.WithFormatter(versionFormatter{version: fmt.Sprintf("%04d", version)}),
		schema.WithDropColumn(true), schema.WithDropIndex(true), schema.WithErrNoPlan(true))
	if errors.Is(err, atlasMigrate.ErrNoPlan) {
		fmt.Println("migration history matches the Ent schema")
		return nil
	}
	if err != nil {
		return fmt.Errorf("Ent/Atlas migration diff: %w", err)
	}
	if opts.Check {
		return fmt.Errorf("schema differs from migration history; generate and review an appended migration")
	}
	generated := fmt.Sprintf("%04d_%s.sql", version, name)
	if err = publish(opts.Directory, staging, generated, original); err != nil {
		return err
	}
	fmt.Printf("generated %s and atlas.sum\n", generated)
	return nil
}

type versionFormatter struct{ version string }

func (formatter versionFormatter) Format(plan *atlasMigrate.Plan) ([]atlasMigrate.File, error) {
	plan.Version = formatter.version
	return atlasMigrate.DefaultFormatter.Format(plan)
}

func waitPostgres(ctx context.Context, dsn string) (err error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	waiting, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err = db.PingContext(waiting); err == nil {
			break
		}
		select {
		case <-waiting.Done():
			return fmt.Errorf("development PostgreSQL readiness: %w", err)
		case <-ticker.C:
		}
	}
	var version int
	if err = db.QueryRowContext(ctx, "SELECT current_setting('server_version_num')::int").Scan(&version); err != nil {
		return err
	}
	if version < 170000 || version >= 180000 {
		return fmt.Errorf("migration generation requires PostgreSQL 17")
	}
	return nil
}
