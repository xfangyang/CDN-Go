//go:build integration

package data

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	entmigrate "cdn-go/app/admin/service/internal/data/ent/migrate"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
)

// M0-05：独立回环 PostgreSQL 使用真实嵌入迁移，不调用 Schema.Create。 / Test real embedded migrations on dedicated loopback PostgreSQL without Schema.Create.
func migrationStartupPostgres(t *testing.T) (*sql.DB, string) {
	t.Helper()
	if admin := os.Getenv("CDN_TEST_POSTGRES_ADMIN_URL"); admin != "" {
		return localPostgres(t, admin)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	postgresPort := network.MustParsePort("5432/tcp")
	postgres, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24",
			Name:         fmt.Sprintf("cdn-go-migration-startup-test-%d", time.Now().UnixNano()),
			ExposedPorts: []string{"5432/tcp"},
			Tmpfs:        map[string]string{"/var/lib/postgresql/data": "rw,size=256m"},
			Env: map[string]string{
				"POSTGRES_DB":       "cdn_go_migration_startup_test",
				"POSTGRES_USER":     "test_only_user",
				"POSTGRES_PASSWORD": "Test-only-startup-migration-password",
			},
			HostConfigModifier: func(host *container.HostConfig) {
				host.PortBindings = network.PortMap{postgresPort: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
			},
			WaitingFor: wait.ForAll(
				wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
				wait.ForMappedPort("5432/tcp"),
			),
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
	dsn := "postgres://test_only_user:Test-only-startup-migration-password@" + address + "/cdn_go_migration_startup_test?sslmode=disable"
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)

	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.PingContext(ctx))
	return db, dsn
}

func migrationStartupTableNames(t *testing.T, ctx context.Context, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx, "SELECT tablename FROM pg_tables WHERE schemaname='public' AND tablename <> 'cdn_schema_migrations' ORDER BY tablename")
	require.NoError(t, err)
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		names = append(names, name)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	return names
}

// M0-05：启动只读检查必须先于建表或播种；迁移与历史篡改影响真实 Ent 入口。 / Read-only startup checks precede schema creation or seeding and gate the real Ent constructor.
func TestM005NewEntClientMigrationCheck(t *testing.T) {
	db, dsn := migrationStartupPostgres(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	t.Setenv("CDN_MASTER_DATABASE_DSN", dsn)
	const staleDSN = "postgres://test_only_user:Test-only-stale-config-password@127.0.0.1:1/test_only_invalid?sslmode=disable"
	cfg := &conf.Bootstrap{Data: &conf.Data{Database: &conf.Data_Database{Driver: "postgres", Source: staleDSN}, Redis: &conf.Data_Redis{Addr: "127.0.0.1:1"}}}
	bootstrapCtx := bootstrap.NewContextWithParam(ctx, nil, cfg, bLogger.NopLogger())
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	client, cleanup, err := NewEntClient(bootstrapCtx)
	require.ErrorIs(t, err, migrate.ErrPending)
	require.Nil(t, client)
	require.Nil(t, cleanup)
	var tables int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public'").Scan(&tables))
	require.Zero(t, tables, "startup must not create history, business tables or seed data")
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	client, cleanup, err = NewEntClient(bootstrapCtx)
	require.NoError(t, err)
	require.Equal(t, staleDSN, bootstrapCtx.GetConfig().GetData().GetDatabase().GetSource(), "M0-06: environment overrides must survive cloned configuration without mutating the context")
	require.NotNil(t, client)
	require.NotNil(t, cleanup)
	t.Cleanup(cleanup)
	// The independent Ent model includes the composite usage-table extension.
	// Compare every name, so a missing table cannot be hidden by an unrelated extra table.
	expectedTableNames := make([]string, 0, len(entmigrate.Tables))
	for _, table := range entmigrate.Tables {
		expectedTableNames = append(expectedTableNames, table.Name)
	}
	require.NotEmpty(t, expectedTableNames)
	slices.Sort(expectedTableNames)
	installedTableNames := migrationStartupTableNames(t, ctx, db)
	require.Equal(t, expectedTableNames, installedTableNames, "committed migrations must install exactly the complete current Ent schema")
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename <> 'cdn_schema_migrations'").Scan(&tables))
	require.Equal(t, len(expectedTableNames), tables, "every current modeled table must be installed exactly once")
	t.Logf("Current Ent schema and migrated PostgreSQL table names match exactly: %d tables", tables)
	var nodeTables int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename IN ('cdn_area','cdn_node','cdn_node_ip','cdn_node_agent','cdn_install_token')").Scan(&nodeTables))
	require.Equal(t, 5, nodeTables, "M3-01 inventory schemas must be installed by committed migrations")
	var nodeTaskTables int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename='cdn_node_task'").Scan(&nodeTaskTables))
	require.Equal(t, 1, nodeTaskTables)
	nodeTaskCount, nodeTaskErr := client.Client().NodeTask.Query().Count(ctx)
	require.NoError(t, nodeTaskErr)
	require.Zero(t, nodeTaskCount, "M3-02 startup must not create node tasks")
	nodeCount, nodeErr := client.Client().Node.Query().Count(ctx)
	require.NoError(t, nodeErr)
	require.Zero(t, nodeCount, "M3-01 startup must not create counted nodes")
	intentCount, intentErr := client.Client().InstallToken.Query().Count(ctx)
	require.NoError(t, intentErr)
	require.Zero(t, intentCount, "M3-01 startup must not issue installation intents")
	rotationCount, err := client.Client().SecretRotation.Query().Count(ctx)
	require.NoError(t, err, "M2-08 progress schema must be installed by committed migrations")
	require.Zero(t, rotationCount, "startup must not create or advance maintenance progress")
	var licenseTables int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename IN ('cdn_license_runtime','cdn_license_event')").Scan(&licenseTables))
	require.Equal(t, 2, licenseTables, "both M2-06 schemas must be installed by committed migrations")
	var systemTables int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename IN ('cdn_announcement','cdn_message','cdn_notification_subscription','cdn_notification_task')").Scan(&systemTables))
	require.Equal(t, 4, systemTables, "all four M2-04 schemas must be installed by committed migrations")
	securityCount, err := client.Client().AccountSecurity.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, securityCount, "M2-01: Ent construction must not create account security state")
	viewerCtx := enttest.NewSystemViewerCtx(ctx)
	userCount, err := client.Client().User.Query().Count(viewerCtx)
	require.NoError(t, err)
	require.Zero(t, userCount, "Ent construction must not seed administrators")
	roleCount, err := client.Client().Role.Query().Count(viewerCtx)
	require.NoError(t, err)
	require.Zero(t, roleCount, "Ent construction must not seed roles")
	recordCount, err := client.Client().IdempotencyRecord.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, recordCount)
	var historyBefore, historyAfter string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT json_agg(row_to_json(h) ORDER BY position)::text FROM public.cdn_schema_migrations h").Scan(&historyBefore))
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, db.QueryRowContext(ctx, "SELECT json_agg(row_to_json(h) ORDER BY position)::text FROM public.cdn_schema_migrations h").Scan(&historyAfter))
	require.Equal(t, historyBefore, historyAfter, "repeat migration must not rewrite history")
	installedTables := tables
	_, err = db.ExecContext(ctx, "UPDATE public.cdn_schema_migrations SET checksum='test-only-tampered-history'")
	require.NoError(t, err)
	rejected, rejectedCleanup, err := NewEntClient(bootstrapCtx)
	require.Error(t, err)
	require.NotErrorIs(t, err, migrate.ErrPending)
	require.Contains(t, err.Error(), "matching manifest prefix")
	require.Nil(t, rejected)
	require.Nil(t, rejectedCleanup)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename <> 'cdn_schema_migrations'").Scan(&tables))
	require.Equal(t, installedTables, tables, "rejecting a tampered manifest must not change installed tables")
	require.Equal(t, installedTableNames, migrationStartupTableNames(t, ctx, db), "rejecting a tampered manifest must not change the installed table-name set")
}

// localPostgres is an opt-in replacement for the container, for machines without Docker:
// CDN_TEST_POSTGRES_ADMIN_URL names a loopback server whose account may create databases.
// Each call gets a fresh, empty database that is dropped at cleanup, like a fresh container.
func localPostgres(t *testing.T, adminURL string) (*sql.DB, string) {
	t.Helper()
	u, err := url.Parse(adminURL)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", u.Hostname(), "a local test server must be on loopback")
	name := fmt.Sprintf("cdn_go_local_%d", time.Now().UnixNano())
	admin, err := sql.Open("pgx", adminURL)
	require.NoError(t, err)
	_, err = admin.ExecContext(t.Context(), "CREATE DATABASE "+name)
	require.NoError(t, err)
	u.Path = "/" + name
	db, err := sql.Open("pgx", u.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
		_, dropErr := admin.ExecContext(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		require.NoError(t, dropErr)
		require.NoError(t, admin.Close())
	})
	require.NoError(t, db.PingContext(t.Context()))
	return db, u.String()
}
