//go:build integration

package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// M0-05：测试专属 PostgreSQL 17 仅绑定回环，清理失败必须报告。 / Run a dedicated loopback-only PostgreSQL 17 and report cleanup failures.
func migrationPostgres(t *testing.T) *sql.DB {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	postgresPort := network.MustParsePort("5432/tcp")
	postgres, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24",
			Name:         fmt.Sprintf("cdn-go-migrate-test-%d", time.Now().UnixNano()),
			ExposedPorts: []string{"5432/tcp"},
			Tmpfs:        map[string]string{"/var/lib/postgresql/data": "rw,size=256m"},
			Env: map[string]string{
				"POSTGRES_DB":       "cdn_go_migrate_test",
				"POSTGRES_USER":     "test_only_user",
				"POSTGRES_PASSWORD": "Test-only-migration-database-password",
			},
			HostConfigModifier: func(host *container.HostConfig) {
				host.PortBindings = network.PortMap{postgresPort: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
			},
			WaitingFor: wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
		},
		Started: true,
	})
	// 启动失败也清理已创建的容器；使用独立清理期限。 / Clean up even partially started containers with an independent deadline.
	if postgres != nil {
		t.Cleanup(func() {
			cleanup, stop := context.WithTimeout(context.Background(), 20*time.Second)
			defer stop()
			if err := postgres.Terminate(cleanup); err != nil {
				t.Errorf("clean disposable PostgreSQL: %v", err)
			}
		})
	}
	require.NoError(t, err, "start disposable PostgreSQL")
	ports, err := postgres.Ports(ctx)
	require.NoError(t, err)
	require.Len(t, ports[postgresPort], 1)
	require.Equal(t, "127.0.0.1", ports[postgresPort][0].HostIP.String(), "test database must only bind loopback")
	address := net.JoinHostPort("127.0.0.1", ports[postgresPort][0].HostPort)
	db, err := sql.Open("pgx", "postgres://test_only_user:Test-only-migration-database-password@"+address+"/cdn_go_migrate_test?sslmode=disable")
	require.NoError(t, err)

	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.PingContext(ctx))
	return db
}

func execMigrationTest(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := db.ExecContext(ctx, statement, args...)
	require.NoError(t, err)
}
func migrationCount(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var count int
	require.NoError(t, db.QueryRowContext(ctx, query).Scan(&count))
	return count
}

// M0-05：真实 PostgreSQL 验证空库、整批回滚、前缀历史、并发及函数语法。 / Real PostgreSQL verifies empty databases, batch rollback, history prefixes, concurrency and SQL function syntax.
func TestM005Postgres(t *testing.T) {
	db := migrationPostgres(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	reset := func() {
		execMigrationTest(t, db, "DROP SCHEMA public CASCADE")
		execMigrationTest(t, db, "CREATE SCHEMA public")
	}
	runnerFor := func(contents map[string]string) *Runner {
		runner, err := newMasterRunner(migrationFS(t, contents))
		require.NoError(t, err)
		return runner
	}
	first := map[string]string{"0001_initial.sql": "CREATE TABLE sample(id bigint PRIMARY KEY); INSERT INTO sample VALUES (1);"}
	t.Run("empty_and_readonly_pending", func(t *testing.T) {
		empty := runnerFor(nil)
		require.ErrorIs(t, empty.Check(ctx, db), ErrPending)
		require.NoError(t, empty.Apply(ctx, db))
		runner := runnerFor(first)
		require.ErrorIs(t, runner.Check(ctx, db), ErrPending)
		require.Equal(t, 1, migrationCount(t, db, "SELECT count(*) FROM pg_tables WHERE schemaname='public'"))
		require.NoError(t, runner.Apply(ctx, db))
		require.NoError(t, runner.Check(ctx, db))
		require.NoError(t, runner.Apply(ctx, db))
		require.Equal(t, 1, migrationCount(t, db, "SELECT count(*) FROM sample"))
		require.Equal(t, 1, migrationCount(t, db, "SELECT count(*) FROM public.cdn_schema_migrations"))
	})
	t.Run("second_file_failure_rolls_back_entire_batch", func(t *testing.T) {
		reset()
		runner := runnerFor(map[string]string{"0001_initial.sql": first["0001_initial.sql"], "0002_fail.sql": "INSERT INTO sample VALUES (2); SELECT test_only_missing_function();"})
		require.Error(t, runner.Apply(ctx, db))
		require.Equal(t, 0, migrationCount(t, db, "SELECT count(*) FROM pg_tables WHERE schemaname='public'"))
		require.ErrorIs(t, runner.Check(ctx, db), ErrPending)
		require.NoError(t, runnerFor(first).Apply(ctx, db))
		pending := runnerFor(map[string]string{"0001_initial.sql": first["0001_initial.sql"], "0002_pending.sql": "INSERT INTO sample VALUES (2);", "0003_fail.sql": "INSERT INTO sample VALUES (3); SELECT test_only_missing_function();"})
		require.Error(t, pending.Apply(ctx, db))
		require.Equal(t, 1, migrationCount(t, db, "SELECT count(*) FROM sample"))
		require.Equal(t, 1, migrationCount(t, db, "SELECT count(*) FROM public.cdn_schema_migrations"))
	})
	t.Run("concurrent_apply_executes_once", func(t *testing.T) {
		reset()
		runner := runnerFor(map[string]string{"0001_initial.sql": "CREATE TABLE sample(id bigint); SELECT pg_sleep(0.1); INSERT INTO sample VALUES (1);"})
		start := make(chan struct{})
		failures := make(chan error, 8)
		var group sync.WaitGroup
		for range 8 {
			group.Go(func() { <-start; failures <- runner.Apply(ctx, db) })
		}
		close(start)
		group.Wait()
		close(failures)
		for err := range failures {
			require.NoError(t, err)
		}
		require.Equal(t, 1, migrationCount(t, db, "SELECT count(*) FROM sample"))
		require.Equal(t, 1, migrationCount(t, db, "SELECT count(*) FROM public.cdn_schema_migrations"))
	})
	t.Run("history_is_strict_manifest_prefix", func(t *testing.T) {
		for _, corrupt := range []string{"UPDATE public.cdn_schema_migrations SET checksum='test-only-tampered'", "UPDATE public.cdn_schema_migrations SET name='0001_wrong.sql'", "UPDATE public.cdn_schema_migrations SET position=2", "INSERT INTO public.cdn_schema_migrations(position,name,checksum) VALUES(2,'0002_unknown.sql','test-only-unknown')"} {
			reset()
			base := runnerFor(first)
			require.NoError(t, base.Apply(ctx, db))
			execMigrationTest(t, db, corrupt)
			extended := runnerFor(map[string]string{"0001_initial.sql": first["0001_initial.sql"], "0002_append.sql": "INSERT INTO sample VALUES (2);"})
			require.Error(t, extended.Check(ctx, db))
			require.Error(t, extended.Apply(ctx, db))
			require.Equal(t, 1, migrationCount(t, db, "SELECT count(*) FROM sample"))
		}
		reset()
		require.NoError(t, runnerFor(first).Apply(ctx, db))
		changed := runnerFor(map[string]string{"0001_initial.sql": "CREATE TABLE renamed(id bigint);"})
		require.Error(t, changed.Apply(ctx, db))
		require.Error(t, runnerFor(nil).Check(ctx, db))
	})
	t.Run("append_and_function_semicolons", func(t *testing.T) {
		reset()
		require.NoError(t, runnerFor(first).Apply(ctx, db))
		runner := runnerFor(map[string]string{"0001_initial.sql": first["0001_initial.sql"], "0002_function.sql": `-- comments may contain semicolons;
CREATE FUNCTION sample_fn() RETURNS text LANGUAGE plpgsql AS $body$
BEGIN
 RETURN 'hello; world';
END;
$body$;
CREATE TABLE function_result(value text); INSERT INTO function_result SELECT sample_fn();`})
		require.ErrorIs(t, runner.Check(ctx, db), ErrPending)
		require.NoError(t, runner.Apply(ctx, db))
		require.NoError(t, runner.Check(ctx, db))
		require.Equal(t, 2, migrationCount(t, db, "SELECT count(*) FROM public.cdn_schema_migrations"))
		var result string
		require.NoError(t, db.QueryRowContext(ctx, "SELECT value FROM function_result").Scan(&result))
		require.Equal(t, "hello; world", result)
	})
	t.Run("lock_wait_respects_context_and_rolls_back", func(t *testing.T) {
		reset()
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", serviceLockID(string(Master)))
		require.NoError(t, err)
		deadline, stop := context.WithTimeout(ctx, 50*time.Millisecond)
		defer stop()
		require.Error(t, runnerFor(first).Apply(deadline, db))
		require.NoError(t, tx.Rollback())
		require.Equal(t, 0, migrationCount(t, db, "SELECT count(*) FROM pg_tables WHERE schemaname='public'"))
		require.NoError(t, runnerFor(first).Apply(ctx, db))
	})
}

// M0-R1：误连、首次并发认领、咨询锁与 DDL 锁超时均在真实 PostgreSQL 验证。 / Verify service isolation, competing ownership claims and both lock deadlines on PostgreSQL.
func TestM0R1MigrationIsolationAndTimeout(t *testing.T) {
	db := migrationPostgres(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	reset := func() { execMigrationTest(t, db, "DROP SCHEMA public CASCADE; CREATE SCHEMA public") }
	runner := func(service Service, files map[string]string) *Runner {
		r, err := New(migrationFS(t, files), Options{Service: service, LockTimeout: 80 * time.Millisecond})
		require.NoError(t, err)
		return r
	}
	for _, owner := range []Service{Master, License} {
		t.Run(string(owner), func(t *testing.T) {
			reset()
			first := runner(owner, nil)
			require.NoError(t, first.Apply(ctx, db))
			require.NoError(t, first.Check(ctx, db))
			other := Master
			if owner == Master {
				other = License
			}
			second := runner(other, nil)
			require.ErrorIs(t, second.Check(ctx, db), ErrServiceIdentity)
			require.ErrorIs(t, second.Apply(ctx, db), ErrServiceIdentity)
			require.Equal(t, 1, migrationCount(t, db, "SELECT count(*) FROM pg_tables WHERE schemaname='public'"))
		})
	}
	t.Run("legacy_unowned_rejected", func(t *testing.T) {
		for _, table := range []string{"cdn_go_schema_migrations", "test_only_unowned"} {
			reset()
			execMigrationTest(t, db, "CREATE TABLE "+table+"(id int)")
			require.ErrorIs(t, runner(License, nil).Apply(ctx, db), ErrServiceIdentity)
		}
	})
	t.Run("first_claim_race", func(t *testing.T) {
		reset()
		results := make(chan error, 2)
		start := make(chan struct{})
		for _, service := range []Service{Master, License} {
			r := runner(service, nil)
			go func() { <-start; results <- r.Apply(ctx, db) }()
		}
		close(start)
		first, second := <-results, <-results
		if first != nil {
			first, second = second, first
		}
		require.NoError(t, first)
		require.ErrorIs(t, second, ErrServiceIdentity)
	})
	t.Run("advisory_wait_has_own_timeout", func(t *testing.T) {
		reset()
		r := runner(Master, nil)
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", r.lockID)
		require.NoError(t, err)
		started := time.Now()
		require.Error(t, r.Apply(ctx, db))
		require.Less(t, time.Since(started), 2*time.Second)
		require.NoError(t, tx.Rollback())
		require.NoError(t, r.Apply(ctx, db))
	})
	t.Run("ddl_lock_timeout_rolls_back_batch", func(t *testing.T) {
		reset()
		initial := map[string]string{"0001_initial.sql": "CREATE TABLE test_lock(id bigint)"}
		require.NoError(t, runner(Master, initial).Apply(ctx, db))
		holder, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		_, err = holder.ExecContext(ctx, "LOCK TABLE test_lock IN ACCESS EXCLUSIVE MODE")
		require.NoError(t, err)
		extended := map[string]string{"0001_initial.sql": initial["0001_initial.sql"], "0002_append.sql": "CREATE TABLE test_rollback(id bigint); ALTER TABLE test_lock ADD COLUMN value text;"}
		started := time.Now()
		require.ErrorContains(t, runner(Master, extended).Apply(ctx, db), "lock timeout")
		require.Less(t, time.Since(started), 2*time.Second)
		require.NoError(t, holder.Rollback())
		require.Equal(t, 0, migrationCount(t, db, "SELECT count(*) FROM pg_tables WHERE tablename='test_rollback'"))
		require.Equal(t, 1, migrationCount(t, db, "SELECT count(*) FROM cdn_schema_migrations"))
	})
}
