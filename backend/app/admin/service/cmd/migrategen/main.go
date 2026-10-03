// Command migrategen 只在隔离开发库生成迁移，不用于客户升级。 / Generate migrations only against an isolated development database, never for customer upgrades.
package main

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

	entMigrate "cdn-go/app/admin/service/internal/data/ent/migrate"
)

type options struct {
	directory, name string
	check           bool
}

func main() {
	var opts options
	flag.StringVar(&opts.directory, "dir", "app/admin/service/migrations", "migration directory")
	flag.StringVar(&opts.name, "name", "", "name for the next migration")
	flag.BoolVar(&opts.check, "check", false, "check history and require no schema diff")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dsn := os.Getenv("CDN_MIGRATION_DEV_URL")
	if err := run(ctx, opts, dsn); err != nil {
		// 连接错误可能带 DSN；错误仍返回，但不打印凭据。 / Preserve failures while redacting connection credentials.
		message := err.Error()
		if dsn != "" {
			message = strings.ReplaceAll(message, dsn, "[development database]")
		}
		fmt.Fprintln(os.Stderr, message)
		os.Exit(1)
	}
}

func run(ctx context.Context, opts options, dsn string) (err error) {
	if err = validateDevURL(dsn); err != nil {
		return err
	}
	if err = waitPostgres(ctx, dsn); err != nil {
		return err
	}
	if (!opts.check && !migrationName.MatchString(opts.name)) || (opts.check && opts.name != "") {
		return fmt.Errorf("provide -name [a-z][a-z0-9_]* or -check")
	}
	if err = os.MkdirAll(opts.directory, 0755); err != nil {
		return err
	}
	lockPath := opts.directory + "/.migrategen.lock"
	lock, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("lock migration directory: %w", err)
	}
	if err = lock.Close(); err != nil {
		return errors.Join(err, os.Remove(lockPath))
	}
	defer func() { err = errors.Join(err, os.Remove(lockPath)) }()
	original, version, err := readHistory(opts.directory)
	if err != nil {
		return err
	}
	if err = checkCommittedHistory(ctx, opts.directory, original); err != nil {
		return err
	}
	if opts.check && version == 1 {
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
	name := opts.name
	if opts.check {
		name = "schema_check"
	}
	// 只重放已校验历史；完整 Ent Tables 是唯一目标模型。 / Replay validated history and use the complete Ent table set as the sole target schema.
	err = schema.Diff(ctx, dsn, name, entMigrate.Tables,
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
	if opts.check {
		return fmt.Errorf("schema differs from migration history; generate and review an appended migration")
	}
	generated := fmt.Sprintf("%04d_%s.sql", version, name)
	if err = publish(opts.directory, staging, generated, original); err != nil {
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
