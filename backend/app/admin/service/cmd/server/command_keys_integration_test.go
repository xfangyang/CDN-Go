//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/crypto"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// R-SEC-01 / R-LIC-10: exercise actual commands in separate processes against
// migrated PostgreSQL and real Redis, including a killed, uncommitted batch.
func TestM208KeyCommandsRealPostgresProcess(t *testing.T) {
	if os.Getenv("CDN_GO_TEST_M208_KEY_PROCESS") == "1" {
		for i, arg := range os.Args {
			if arg == "--" {
				os.Args = os.Args[i+1:]
				if err := runApp(); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				os.Exit(0)
			}
		}
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	pgAddress := m208Container(t, ctx, "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24", "5432", []string{"--tmpfs", "/var/lib/postgresql/data:rw,size=256m", "-e", "POSTGRES_DB=test_only_m208", "-e", "POSTGRES_USER=test_only_m208", "-e", "POSTGRES_PASSWORD=TEST-ONLY-M208-database-password"}, nil)
	redisAddress := m208Container(t, ctx, "redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0", "6379", nil, []string{"redis-server", "--save", "", "--appendonly", "no"})
	dsn := "postgres://test_only_m208:TEST-ONLY-M208-database-password@" + pgAddress + "/test_only_m208?sslmode=disable"
	configDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(configDir, "fixture.yaml"), []byte("data:\n  database:\n    driver: postgres\n  redis:\n    db: 0\n"), 0600))
	t.Setenv("CDN_MASTER_DATABASE_DSN", dsn)
	t.Setenv("CDN_MASTER_REDIS_ADDR", redisAddress)
	keysFile := filepath.Join(t.TempDir(), "test-only-data.json")
	t.Setenv("CDN_MASTER_KEYS_FILE", keysFile)
	oldBytes, newBytes := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	writeKeys := func(active string, old bool) {
		keys := map[string][]byte{"test-new": newBytes}
		if old {
			keys["test-old"] = oldBytes
		}
		raw, err := json.Marshal(map[string]any{"active": active, "keys": keys})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(keysFile, raw, 0600))
	}
	writeKeys("test-old", true)
	command := func(args ...string) *exec.Cmd {
		executable, err := os.Executable()
		require.NoError(t, err)
		cmd := exec.CommandContext(ctx, executable, append([]string{"-test.run=^TestM208KeyCommandsRealPostgresProcess$", "--", "cdn-master"}, append(args, "--conf", configDir)...)...)
		cmd.Env = append(os.Environ(), "CDN_GO_TEST_M208_KEY_PROCESS=1")
		return cmd
	}
	run := func(args ...string) biz.RotationProgress {
		raw, err := command(append([]string{"keys"}, args...)...).CombinedOutput()
		require.NoError(t, err, "maintenance command must succeed")
		var p biz.RotationProgress
		found := false
		for _, line := range bytes.Split(raw, []byte{'\n'}) {
			if bytes.HasPrefix(line, []byte(`{"targetKeyId"`)) {
				require.NoError(t, json.Unmarshal(line, &p))
				found = true
			}
		}
		require.True(t, found, "command must emit structured progress")
		require.NotContains(t, string(raw), "TEST ONLY confidential", "command output must never contain plaintext")
		return p
	}
	require.Eventually(t, func() bool {
		conn, err := pgx.Connect(ctx, dsn)
		if err != nil {
			return false
		}
		return conn.Close(ctx) == nil
	}, 20*time.Second, 50*time.Millisecond)
	cache := redis.NewClient(&redis.Options{Addr: redisAddress})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	require.Eventually(t, func() bool { return cache.Ping(ctx).Err() == nil }, 10*time.Second, 50*time.Millisecond)
	raw, err := command("migrate").CombinedOutput()
	require.NoError(t, err, "embedded migration command must succeed")
	require.NotContains(t, string(raw), "TEST ONLY confidential")
	db, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close(context.Background())) })
	old, err := crypto.NewKeyring("test-old", map[string][]byte{"test-old": oldBytes})
	require.NoError(t, err)
	seal := func(aad string) string {
		value, e := old.Seal(aad, []byte("TEST ONLY confidential original"))
		require.NoError(t, e)
		return value
	}
	totpCipher := seal("master:totp:0:42")
	_, err = db.Exec(ctx, "INSERT INTO sys_user_mfa_factors(tenant_id,user_id,method,secret_hash) VALUES(0,42,'TOTP',$1)", totpCipher)
	require.NoError(t, err)
	// An unactivated/blocked instance is read-only; maintenance is explicitly permitted by U-022.
	_, err = db.Exec(ctx, "INSERT INTO cdn_license_runtime(id,deployment_id,credential_ciphertext,blocked_reason,created_at,updated_at) VALUES(1,'test-only-instance',$1,'TEST_ONLY_DENIED',now(),now())", seal("master:license-instance:test-only-instance"))
	require.NoError(t, err)
	operation := "TEST-ONLY-M208-operation"
	enroll, err := json.Marshal(data.MfaEnrollChallengeContext{UserID: 42, Audience: "user", Secret: seal("master:mfa-enroll:user:0:42:" + operation)})
	require.NoError(t, err)
	require.NoError(t, cache.Set(ctx, "mfa:enroll:"+operation, enroll, time.Minute).Err())
	ttlBefore, err := cache.TTL(ctx, "mfa:enroll:"+operation).Result()
	require.NoError(t, err)
	writeKeys("test-new", true)
	p := run("reencrypt", "--batch-size", "1", "--max-batches", "1")
	require.False(t, p.Complete)
	require.Equal(t, uint64(1), p.Rewritten)
	require.Equal(t, p, run("status"))
	writeKeys("test-new", false)
	for _, role := range []string{"api", "task"} {
		output, e := command(role).CombinedOutput()
		require.Error(t, e, "removing the previous key before verification must reject both roles")
		require.Contains(t, string(output), "INVALID_CIPHERTEXT")
		require.NotContains(t, string(output), totpCipher)
	}
	writeKeys("test-new", true)
	lock, err := db.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lock.Rollback(context.Background()) })
	_, err = lock.Exec(ctx, "SELECT id FROM cdn_secret_rotation WHERE id=1 FOR UPDATE")
	require.NoError(t, err)
	crash := command("keys", "reencrypt", "--batch-size", "1")
	var crashOutput bytes.Buffer
	crash.Stdout, crash.Stderr = &crashOutput, &crashOutput
	require.NoError(t, crash.Start())
	t.Cleanup(func() {
		if crash.ProcessState == nil {
			_ = crash.Process.Kill()
			_ = crash.Wait()
		}
	})
	observer, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, observer.Close(context.Background())) })
	require.Eventually(t, func() bool {
		var waiting bool
		err := observer.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%cdn_secret_rotation%')").Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 50*time.Millisecond)
	require.NoError(t, crash.Process.Signal(syscall.SIGKILL))
	require.Error(t, crash.Wait())
	require.NoError(t, lock.Rollback(ctx))
	require.Equal(t, p, run("status"), "a killed batch cannot advance persisted progress")
	p = run("reencrypt", "--batch-size", "1")
	require.True(t, p.Complete)
	require.Equal(t, uint64(3), p.Rewritten)
	writeKeys("test-new", false)
	require.True(t, run("reencrypt", "--batch-size", "1").Complete, "verified data survives a process restart without the old key")
	ttlAfter, err := cache.TTL(ctx, "mfa:enroll:"+operation).Result()
	require.NoError(t, err)
	require.Positive(t, ttlAfter)
	require.LessOrEqual(t, ttlAfter, ttlBefore)
	var ciphertext string
	require.NoError(t, db.QueryRow(ctx, "SELECT credential_ciphertext FROM cdn_license_runtime WHERE id=1").Scan(&ciphertext))
	current, err := crypto.NewKeyring("test-new", map[string][]byte{"test-new": newBytes})
	require.NoError(t, err)
	plain, err := current.Open("master:license-instance:test-only-instance", ciphertext)
	require.NoError(t, err)
	require.True(t, string(plain) == "TEST ONLY confidential original")
	clear(plain)
}

func m208Container(t *testing.T, ctx context.Context, image, port string, options, args []string) string {
	t.Helper()
	command := append([]string{"run", "-d", "--rm", "--publish", "127.0.0.1::" + port}, options...)
	command = append(append(command, image), args...)
	output, err := exec.CommandContext(ctx, "docker", command...).Output()
	require.NoError(t, err, "start disposable integration container")
	id := strings.TrimSpace(string(output))
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		require.NoError(t, exec.CommandContext(cleanup, "docker", "rm", "-f", id).Run())
	})
	output, err = exec.CommandContext(ctx, "docker", "port", id, port+"/tcp").Output()
	require.NoError(t, err)
	address := strings.TrimSpace(string(output))
	require.True(t, strings.HasPrefix(address, "127.0.0.1:"))
	return address
}
