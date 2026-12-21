//go:build integration

package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entSQL "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/idempotencyrecord"
	"cdn-go/app/admin/service/internal/data/ent/sysconfig"
	"cdn-go/pkg/idempotency"
)

// 仅创建并清理本测试的 PostgreSQL 17 容器，不连接外部数据库。 / Create and clean up only this test's PostgreSQL 17 container, never an external database.
func idempotencyPostgres(t *testing.T, audited ...bool) *ent.Client {
	t.Helper()
	if admin := os.Getenv("CDN_TEST_POSTGRES_ADMIN_URL"); admin != "" {
		db, _ := localPostgres(t, admin)
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		return idempotencyClientOn(t, ctx, db, audited)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	postgresPort := network.MustParsePort("5432/tcp")
	postgres, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24",
			Name:         fmt.Sprintf("cdn-go-idempotency-test-%d", time.Now().UnixNano()),
			ExposedPorts: []string{"5432/tcp"},
			Tmpfs:        map[string]string{"/var/lib/postgresql/data": "rw,size=256m"},
			Env: map[string]string{
				"POSTGRES_DB":       "cdn_go_idempotency_test",
				"POSTGRES_USER":     "test_only_user",
				"POSTGRES_PASSWORD": "Test-only-idempotency-database-password",
			},
			HostConfigModifier: func(host *container.HostConfig) {
				host.PortBindings = network.PortMap{postgresPort: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
			},
			// Logs alone do not guarantee Docker has published its loopback port yet.
			// Still fail closed on a stopped container, missing binding or unreachable SQL listener.
			WaitingFor: wait.ForAll(
				wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
				wait.ForListeningPort("5432/tcp"),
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
	db, err := sql.Open("pgx", "postgres://test_only_user:Test-only-idempotency-database-password@"+address+"/cdn_go_idempotency_test?sslmode=disable")
	require.NoError(t, err)
	return idempotencyClientOn(t, ctx, db, audited)
}

// idempotencyClientOn builds the ent client on a ready PostgreSQL database and creates the schema.
func idempotencyClientOn(t *testing.T, ctx context.Context, db *sql.DB, audited []bool) *ent.Client {
	t.Helper()
	var err error
	var driver dialect.Driver = entSQL.OpenDB(dialect.Postgres, db)
	if len(audited) > 0 && audited[0] {
		driver = &auditDriver{driver}
	}
	client := ent.NewClient(ent.Driver(driver))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err = db.PingContext(ctx); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("PostgreSQL did not become ready: %v", err)
		case <-ticker.C:
		}
	}
	require.NoError(t, client.Schema.Create(ctx))
	_, err = client.ExecContext(ctx, "SELECT setval(pg_get_serial_sequence('cdn_idempotency_records', 'id'), 9007199254740993, false)")
	require.NoError(t, err)
	return client
}

func idempotencyTx(t *testing.T, client *ent.Client, ctx context.Context) (*ent.Tx, *IdempotencyRepo) {
	t.Helper()
	tx, err := client.Tx(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Errorf("rollback test transaction: %v", err)
		}
	})
	repo, err := NewIdempotencyRepo(tx)
	require.NoError(t, err)
	return tx, repo
}

func idempotencyRequest(key string) idempotency.Request {
	return idempotency.Request{Identity: idempotency.Identity{Kind: "test-user", ID: 9007199254740993}, Key: key, Action: "POST /test/actions/first", Normalized: []byte("normalized-test-value")}
}

func idempotencyWork(tx *ent.Tx, name string) func(context.Context) ([]byte, error) {
	return func(ctx context.Context) ([]byte, error) {
		_, err := tx.SysConfig.Create().SetKey("test-only-business-" + name).SetValue("one mutation").Save(ctx)
		return []byte(`{"id":"9007199254740993","result":"test-only-success"}`), err
	}
}

// M0-04：真实 PG 验证同事务提交、并发分类、回滚、期限与重新授权。 / Real PostgreSQL verifies atomic commits, concurrency classification, rollback, expiry and reauthorization.
func TestIdempotencyPostgres_M0_04(t *testing.T) {
	client := idempotencyPostgres(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	executor, err := idempotency.New("master", "POST /test/actions/first", "POST /test/actions/second")
	require.NoError(t, err)
	allow := func(context.Context) error { return nil }
	noWork := func(context.Context) ([]byte, error) {
		t.Fatal("request unexpectedly executed business work")
		return nil, nil
	}

	t.Run("parallel_distinguishes_and_releases_loser_locks", func(t *testing.T) {
		request := idempotencyRequest("test-only-parallel")
		first, firstRepo := idempotencyTx(t, client, ctx)
		result, err := executor.Execute(ctx, firstRepo, request, allow, idempotencyWork(first, "parallel"))
		require.NoError(t, err)
		require.False(t, result.Replayed)
		require.Zero(t, client.IdempotencyRecord.Query().Where(idempotencyrecord.KeyHashEQ(keyHash(request.Key))).CountX(ctx), "uncommitted results leaked")
		_, sameRepo := idempotencyTx(t, client, ctx)
		_, err = executor.Execute(ctx, sameRepo, request, allow, noWork)
		require.ErrorIs(t, err, idempotency.ErrInProgress)
		different := request
		different.Normalized = []byte("different-value")
		losing, losingRepo := idempotencyTx(t, client, ctx)
		_, err = executor.Execute(ctx, losingRepo, different, allow, noWork)
		require.ErrorIs(t, err, idempotency.ErrConflict)
		// 失败者事务继续写入，且另一个相同竞争者仍应为冲突而非执行中。 / The loser can keep writing, and another matching contender must still conflict rather than appear in progress.
		_, err = losing.SysConfig.Create().SetKey("test-only-loser-still-usable").SetValue("test").Save(ctx)
		require.NoError(t, err)
		_, anotherRepo := idempotencyTx(t, client, ctx)
		_, err = executor.Execute(ctx, anotherRepo, different, allow, noWork)
		require.ErrorIs(t, err, idempotency.ErrConflict)
		rebound, err := NewIdempotencyRepo(first)
		require.NoError(t, err)
		_, err = executor.Execute(ctx, rebound, request, allow, noWork)
		require.ErrorIs(t, err, idempotency.ErrInProgress, "own uncommitted result was replayed")
		require.NoError(t, first.Commit())
		replayTx, replayRepo := idempotencyTx(t, client, ctx)
		replayed, err := executor.Execute(ctx, replayRepo, request, allow, noWork)
		require.NoError(t, err)
		require.True(t, replayed.Replayed)
		require.Equal(t, result.Result, replayed.Result)
		require.NoError(t, replayTx.Commit())
		require.Equal(t, 1, client.SysConfig.Query().Where(sysconfig.KeyEQ("test-only-business-parallel")).CountX(ctx))
	})

	t.Run("simultaneous_identical_requests_execute_once", func(t *testing.T) {
		parallelCtx, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		const competitors = 8
		start := make(chan struct{})
		finish := make(chan struct{})
		outcomes := make(chan error, competitors)
		var businessCalls atomic.Int32
		for range competitors {
			go func() {
				tx, err := client.Tx(parallelCtx)
				if err != nil {
					outcomes <- err
					return
				}
				repo, err := NewIdempotencyRepo(tx)
				if err != nil {
					outcomes <- errors.Join(err, tx.Rollback())
					return
				}
				<-start
				_, err = executor.Execute(parallelCtx, repo, idempotencyRequest("test-only-simultaneous"), allow, func(ctx context.Context) ([]byte, error) {
					businessCalls.Add(1)
					value, err := idempotencyWork(tx, "simultaneous")(ctx)
					if err != nil {
						return nil, err
					}
					select {
					case <-finish:
						return value, nil
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				})
				if err == nil {
					err = tx.Commit()
				} else {
					err = errors.Join(err, tx.Rollback())
				}
				outcomes <- err
			}()
		}
		close(start)
		for range competitors - 1 {
			select {
			case err := <-outcomes:
				require.ErrorIs(t, err, idempotency.ErrInProgress)
			case <-parallelCtx.Done():
				t.Fatal("concurrent requests blocked instead of returning an immediate conflict")
			}
		}
		close(finish)
		require.NoError(t, <-outcomes)
		require.Equal(t, int32(1), businessCalls.Load())
		require.Equal(t, 1, client.SysConfig.Query().Where(sysconfig.KeyEQ("test-only-business-simultaneous")).CountX(ctx))
	})

	t.Run("committed_conflict_and_scope", func(t *testing.T) {
		original := idempotencyRequest("test-only-parallel")
		for _, change := range []string{"action", "body"} {
			request := original
			if change == "action" {
				request.Action = "POST /test/actions/second"
			} else {
				request.Normalized = []byte("different")
			}
			_, repo := idempotencyTx(t, client, ctx)
			_, err := executor.Execute(ctx, repo, request, allow, noWork)
			require.ErrorIs(t, err, idempotency.ErrConflict)
		}
		for _, change := range []string{"identity", "identity-kind", "service"} {
			request := original
			active := executor
			switch change {
			case "identity":
				request.Identity.ID++
			case "identity-kind":
				request.Identity.Kind = "different-test-identity"
			case "service":
				active, err = idempotency.New("license", original.Action)
				require.NoError(t, err)
			}
			tx, repo := idempotencyTx(t, client, ctx)
			outcome, err := active.Execute(ctx, repo, request, allow, idempotencyWork(tx, change))
			require.NoError(t, err)
			require.False(t, outcome.Replayed)
			require.NoError(t, tx.Commit())
		}
	})

	t.Run("business_and_commit_rollback_retry", func(t *testing.T) {
		for _, stage := range []string{"business", "commit"} {
			request := idempotencyRequest("test-only-rollback-" + stage)
			tx, repo := idempotencyTx(t, client, ctx)
			failure := errors.New("test-only rejected transaction")
			work := idempotencyWork(tx, "rollback-"+stage)
			_, err := executor.Execute(ctx, repo, request, allow, func(ctx context.Context) ([]byte, error) {
				result, err := work(ctx)
				if err != nil {
					return nil, err
				}
				if stage == "business" {
					return nil, failure
				}
				return result, nil
			})
			if stage == "business" {
				require.ErrorIs(t, err, failure)
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, tx.Rollback())
			require.Zero(t, client.IdempotencyRecord.Query().Where(idempotencyrecord.KeyHashEQ(keyHash(request.Key))).CountX(ctx))
			require.Zero(t, client.SysConfig.Query().Where(sysconfig.KeyEQ("test-only-business-rollback-"+stage)).CountX(ctx))
			retry, retryRepo := idempotencyTx(t, client, ctx)
			outcome, err := executor.Execute(ctx, retryRepo, request, allow, idempotencyWork(retry, "rollback-"+stage))
			require.NoError(t, err)
			require.False(t, outcome.Replayed)
			require.NoError(t, retry.Commit())
		}
	})

	t.Run("exact_24_hours_and_expired_key_reuse", func(t *testing.T) {
		request := idempotencyRequest("test-only-expiry")
		tx, repo := idempotencyTx(t, client, ctx)
		_, err := executor.Execute(ctx, repo, request, allow, idempotencyWork(tx, "expiry-first"))
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
		saved := client.IdempotencyRecord.Query().Where(idempotencyrecord.KeyHashEQ(keyHash(request.Key))).OnlyX(ctx)
		require.Equal(t, 24*time.Hour, saved.ExpiresAt.Sub(saved.CreatedAt))
		scope := idempotency.Scope{Service: "master", Identity: request.Identity, Key: request.Key}
		fingerprint := idempotency.Fingerprint(request.Action, request.Normalized)
		before, beforeRepo := idempotencyTx(t, client, ctx)
		record, err := beforeRepo.Claim(ctx, scope, fingerprint, saved.ExpiresAt.Add(-time.Nanosecond))
		require.NoError(t, err)
		require.NotNil(t, record)
		require.NoError(t, before.Rollback())
		boundary, boundaryRepo := idempotencyTx(t, client, ctx)
		record, err = boundaryRepo.Claim(ctx, scope, fingerprint, saved.ExpiresAt)
		require.NoError(t, err)
		require.Nil(t, record)
		require.NoError(t, boundary.Rollback())
		require.NoError(t, client.IdempotencyRecord.UpdateOneID(saved.ID).SetExpiresAt(time.Now().Add(-time.Second)).Exec(ctx))
		retry, retryRepo := idempotencyTx(t, client, ctx)
		request.Normalized = []byte("new request after expiry")
		outcome, err := executor.Execute(ctx, retryRepo, request, allow, idempotencyWork(retry, "expiry-new"))
		require.NoError(t, err)
		require.False(t, outcome.Replayed)
		require.NoError(t, retry.Commit())
		require.Equal(t, 1, client.IdempotencyRecord.Query().Where(idempotencyrecord.KeyHashEQ(keyHash(request.Key))).CountX(ctx))
	})

	t.Run("replay_requires_current_authentication_and_authorization", func(t *testing.T) {
		for _, reason := range []string{"session-expired", "permission-revoked"} {
			_, repo := idempotencyTx(t, client, ctx)
			denied := fmt.Errorf("test-only %s", reason)
			result, err := executor.Execute(ctx, repo, idempotencyRequest("test-only-parallel"), func(context.Context) error { return denied }, noWork)
			require.ErrorIs(t, err, denied)
			require.Empty(t, result.Result)
		}
	})

	t.Run("M0R1_nil_results_and_expiry_cleanup", func(t *testing.T) {
		tx, repo := idempotencyTx(t, client, ctx)
		request := idempotencyRequest("test-only-empty-result")
		_, err := executor.Execute(ctx, repo, request, allow, func(context.Context) ([]byte, error) { return nil, nil })
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
		rows, err := client.QueryContext(ctx, "SELECT result IS NOT NULL AND octet_length(result) = 0, fingerprint LIKE 'v1:%' FROM cdn_idempotency_records WHERE key_hash = $1", keyHash(request.Key))
		require.NoError(t, err)
		require.True(t, rows.Next())
		var nonnull, versioned bool
		require.NoError(t, rows.Scan(&nonnull, &versioned))
		require.NoError(t, rows.Close())
		require.True(t, nonnull)
		require.True(t, versioned)
		// 同一事务固定 now()，精确测试边界。 / Transaction-stable now() proves the strict expiry boundary.
		boundary, _ := idempotencyTx(t, client, ctx)
		_, err = boundary.ExecContext(ctx, "UPDATE cdn_idempotency_records SET expires_at = now()")
		require.NoError(t, err)
		cleaner := NewIdempotencyCleaner(boundary)
		count, err := cleaner.DeleteExpired(ctx, 2)
		require.NoError(t, err)
		require.Zero(t, count)
		_, err = boundary.ExecContext(ctx, "UPDATE cdn_idempotency_records SET expires_at = now() - interval '1 microsecond'")
		require.NoError(t, err)
		count, err = cleaner.DeleteExpired(ctx, 2)
		require.NoError(t, err)
		require.Equal(t, int64(2), count)
		// 未提交且持锁的行不被并发清理器删除。 / Concurrent cleaners skip rows locked by this transaction.
		count, err = NewIdempotencyCleaner(client).DeleteExpired(ctx, 1000)
		require.NoError(t, err)
		require.Zero(t, count)
		require.NoError(t, boundary.Rollback())
	})

	t.Run("postgres_column_contracts", func(t *testing.T) {
		rows, err := client.QueryContext(ctx, "SELECT column_name, data_type FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'cdn_idempotency_records'")
		require.NoError(t, err)
		columns := make(map[string]string)
		for rows.Next() {
			var name, kind string
			require.NoError(t, rows.Scan(&name, &kind))
			columns[name] = kind
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		require.Equal(t, "bigint", columns["id"])
		require.Equal(t, "bigint", columns["identity_id"])
		require.Equal(t, "timestamp with time zone", columns["created_at"])
		require.Equal(t, "timestamp with time zone", columns["updated_at"])
		require.Equal(t, "timestamp with time zone", columns["expires_at"])
		require.NotContains(t, columns, "tenant_id")
		saved := client.IdempotencyRecord.Query().FirstX(ctx)
		require.Equal(t, uint64(9007199254740993), saved.IdentityID)
		require.Greater(t, saved.ID, uint64(9007199254740991))
		var legacyType string
		rows, err = client.QueryContext(ctx, "SELECT data_type FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'sys_users' AND column_name = 'id'")
		require.NoError(t, err)
		require.True(t, rows.Next())
		require.NoError(t, rows.Scan(&legacyType))
		require.NoError(t, rows.Close())
		require.Equal(t, "bigint", legacyType, "GoWind uint32 Ent schema currently uses bigint on PostgreSQL; Go/Proto ID remains uint32")
	})
}
