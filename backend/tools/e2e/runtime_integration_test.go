//go:build integration

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	utilcrypto "github.com/tx7do/go-utils/crypto"

	"cdn-go/pkg/task"
)

// M0-08：真实 API 只入队；task 消费、重启和重投保留收件与通知幂等性。 / Real processes preserve producer-only APIs and idempotent delivery across worker restarts and replays.
func TestM008RuntimeProcesses(t *testing.T) {
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	f := &fixture{root: root, temp: t.TempDir()}
	defer func() { require.NoError(t, f.cleanup()) }()
	buildContext, stopBuild := context.WithTimeout(t.Context(), 5*time.Minute)
	buildErr := f.prepareBinaries(buildContext)
	stopBuild()
	require.NoError(t, buildErr)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	binary := filepath.Join(f.binaryDir, "cdn-master")
	postgres := runtimeContainer(t, ctx, "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24", "5432", map[string]string{
		"POSTGRES_DB": "cdn_go_e2e", "POSTGRES_USER": "e2e", "POSTGRES_PASSWORD": fakeDatabasePassword,
	}, nil)
	dsn := "postgres://e2e:" + fakeDatabasePassword + "@" + postgres + "/cdn_go_e2e?sslmode=disable"
	apiAddress, obsoleteSSE := runtimeFreeAddress(t), runtimeFreeAddress(t)
	configDir := filepath.Join(f.temp, "api-configs")
	require.NoError(t, f.writeMasterConfig(configDir, dsn, "127.0.0.1:0", apiAddress, obsoleteSSE))
	env := append(cleanEnvironment(), "CDN_GO_CRYPTO_KEY="+fakeSigningKey, "AUDIT_ARCHIVE_DIR="+filepath.Join(f.temp, "audit"))
	env, err = f.prepareMasterAuth(env)
	require.NoError(t, err)
	runtimeRejectPendingMigrations(t, ctx, binary, configDir, env, dsn)
	runtimeMigrate(t, ctx, binary, configDir, env, dsn)
	redisAddress := runtimeContainer(t, ctx, "redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0", "6379", nil, []string{"redis-server", "--save", "", "--appendonly", "no"})
	require.NoError(t, f.writeMasterConfig(configDir, dsn, redisAddress, apiAddress, obsoleteSSE))
	api, err := f.start("integration master api", f.binaryDir, env, binary, "api", "--conf", configDir)
	require.NoError(t, err)
	_, apiPort, err := net.SplitHostPort(apiAddress)
	require.NoError(t, err)
	endpoint := "https://localhost:" + apiPort
	require.NoError(t, waitFrontend(ctx, api, endpoint+"/api/admin/v1/captcha", f.masterTLS.Roots))
	require.NoError(t, f.bootstrapMasterPassword(ctx, endpoint, redisAddress))
	require.NoError(t, f.seedMasterLicense(ctx, dsn))
	db, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close(context.Background())) })
	cache := redis.NewClient(&redis.Options{Addr: redisAddress})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	queueOptions := asynq.RedisClientOpt{Addr: redisAddress, DB: 1}
	inspector := asynq.NewInspector(queueOptions)
	t.Cleanup(func() { require.NoError(t, inspector.Close()) })
	producer := asynq.NewClient(queueOptions)
	t.Cleanup(func() { require.NoError(t, producer.Close()) })
	client := f.masterHTTPClient(5 * time.Second)
	t.Cleanup(client.CloseIdleConnections)
	token, userID := runtimeLogin(t, ctx, client, cache, endpoint)

	streamContext, stopStream := context.WithCancel(ctx)
	defer stopStream()
	streamRequest, err := http.NewRequestWithContext(streamContext, http.MethodGet, endpoint+"/events?stream="+strconv.FormatUint(uint64(userID), 10), nil)
	require.NoError(t, err)
	streamRequest.Header.Set("Authorization", "Bearer "+token)
	streamClient := f.masterHTTPClient(0)
	t.Cleanup(streamClient.CloseIdleConnections)
	stream, err := streamClient.Do(streamRequest)
	require.NoError(t, err)
	defer func() { require.NoError(t, stream.Body.Close()) }()
	require.Equal(t, http.StatusOK, stream.StatusCode)
	require.Contains(t, stream.Header.Get("Content-Type"), "text/event-stream")
	streamIDs, streamDone := runtimeStreamIDs(stream.Body)

	broadcastID := runtimeSendMessage(t, ctx, client, endpoint, token, map[string]any{"targetAll": true})
	directID := runtimeSendMessage(t, ctx, client, endpoint, token, map[string]any{"recipientUserId": userID})
	servers, err := inspector.Servers()
	require.NoError(t, err)
	require.Empty(t, servers, "API must not start a queue consumer")
	schedules, err := inspector.SchedulerEntries()
	require.NoError(t, err)
	require.Empty(t, schedules, "API must not register scheduled jobs")
	pending, err := inspector.ListPendingTasks("default")
	if !errors.Is(err, asynq.ErrQueueNotFound) {
		require.NoError(t, err)
	}
	require.Empty(t, pending, "M2-04 API commits durable intents rather than relying on Redis enqueue")
	var outboxIDs []uint64
	rows, err := db.Query(ctx, "SELECT id FROM cdn_outbox WHERE type='INTERNAL_FANOUT' ORDER BY id")
	require.NoError(t, err)
	for rows.Next() {
		var id uint64
		require.NoError(t, rows.Scan(&id))
		outboxIDs = append(outboxIDs, id)
	}
	require.NoError(t, rows.Err())
	rows.Close()
	require.Len(t, outboxIDs, 2, "both real HTTP operations must persist exactly one intent without delivering")
	for _, id := range outboxIDs {
		state := runtimeOutbox(t, ctx, db, id)
		require.Equal(t, "PENDING", state.status)
		require.Zero(t, state.attempts)
	}
	require.Zero(t, runtimeRecipientCount(t, ctx, db, broadcastID))
	require.Zero(t, runtimeRecipientCount(t, ctx, db, directID))
	var ledgerCount int
	require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM sys_notification_deliveries WHERE related_id=$1", directID).Scan(&ledgerCount))
	require.Zero(t, ledgerCount, "only task may create the delivery attempt")
	// API 就绪和真实投递后仍不得出现消费者、调度器或收件行。 / Observe the ready API after submission without permitting background work.
	require.Never(t, func() bool {
		active, queryErr := inspector.Servers()
		require.NoError(t, queryErr)
		return len(active) != 0 || runtimeRecipientCount(t, ctx, db, broadcastID) != 0 || runtimeRecipientCount(t, ctx, db, directID) != 0
	}, time.Second, 100*time.Millisecond)

	// 占住 task 声明的两个端口，真实 worker 仍必须启动。 / Occupy both declared task ports while requiring the real worker to start.
	taskHTTP, taskSSE := runtimeOccupiedAddress(t), runtimeOccupiedAddress(t)
	taskConfig := filepath.Join(f.temp, "task-configs")
	require.NoError(t, f.writeMasterConfig(taskConfig, dsn, redisAddress, taskHTTP, taskSSE))
	// Include the sold-package expiry, usage and arrears schedules alongside
	// the original maintenance and delivery jobs (M5-02, M5-07 and M5-08).
	expectedSchedules := map[string]bool{
		task.AuditLogArchiveTaskType:           true,
		task.NotificationDeliverySweepTaskType: true,
		task.IdempotencyCleanupTaskType:        true,
		"cdn:license:check":                    true,
		"cdn:mail:dispatch":                    true,
		"cdn:system:dispatch":                  true,
		"cdn:package:expiry":                   true,
		"cdn:package:usage":                    true,
		"cdn:finance:arrears":                  true,
		"cdn:waf:sync":                         true, // R-WAF-03: subscription library sync (M7-09).
	}
	worker, err := f.start("integration master task", f.binaryDir, env, binary, "task", "--conf", taskConfig)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		runtimeRequireAlive(t, worker)
		entries, listErr := inspector.SchedulerEntries()
		require.NoError(t, listErr)
		return len(entries) == len(expectedSchedules)
	}, 20*time.Second, 100*time.Millisecond)
	// M0-R1：直接复用真实调度登记中的任务及选项，证明同周期重复入队被 Redis 拒绝。 / Reuse real scheduler options to verify duplicate periodic jobs are rejected by Redis.
	schedules, err = inspector.SchedulerEntries()
	require.NoError(t, err)
	require.Len(t, schedules, len(expectedSchedules))
	for _, schedule := range schedules {
		require.True(t, expectedSchedules[schedule.Task.Type()], schedule.Task.Type())
		delete(expectedSchedules, schedule.Task.Type())
		options := append(append([]asynq.Option{}, schedule.Opts...), asynq.Queue("test-only-periodic"))
		_, enqueueErr := producer.EnqueueContext(ctx, schedule.Task, options...)
		require.NoError(t, enqueueErr, schedule.Task.Type())
		_, enqueueErr = producer.EnqueueContext(ctx, schedule.Task, options...)
		require.ErrorIs(t, enqueueErr, asynq.ErrDuplicateTask, schedule.Task.Type())
	}
	require.Empty(t, expectedSchedules)
	var users int
	require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM sys_users WHERE deleted_at IS NULL").Scan(&users))
	require.Eventually(t, func() bool {
		runtimeRequireAlive(t, worker)
		return runtimeRecipientCount(t, ctx, db, broadcastID) == users && runtimeRecipientCount(t, ctx, db, directID) == 1 && runtimeDelivery(t, ctx, db, directID).status == "SENT"
	}, 20*time.Second, 100*time.Millisecond)
	runtimeAwaitEvents(t, streamIDs, streamDone, broadcastID, directID)
	for _, id := range outboxIDs {
		require.Eventually(t, func() bool { return runtimeOutbox(t, ctx, db, id).status == "SUCCEEDED" }, 5*time.Second, 100*time.Millisecond)
	}
	after := runtimeDelivery(t, ctx, db, directID)
	require.Equal(t, 1, after.attempts)
	initialRecipients := runtimeRecipientSnapshot(t, ctx, db, broadcastID, directID)
	runtimeStopProcess(t, f, worker)

	// 进程停止后重复入队，重启必须消费但不能重复创建收件行或再次发送已完成通知。 / Replay while stopped; restart consumes tasks without repeating completed delivery.
	// Retain legacy handler replay coverage alongside the new durable outbox assertions.
	broadcastPayload, err := json.Marshal(&task.BroadcastMessageTaskData{MessageId: broadcastID})
	require.NoError(t, err)
	directPayload, err := json.Marshal(&task.NotificationDispatchTaskData{DeliveryId: uint32(after.id), Target: strconv.FormatUint(uint64(userID), 10), Title: "M0-08 test-only message", Content: "M0-08 test-only content"})
	require.NoError(t, err)
	payloads := map[string][]byte{task.BroadcastMessageTaskType: broadcastPayload, task.NotificationDispatchTaskType: directPayload}
	var replayIDs []string
	for _, kind := range []string{task.BroadcastMessageTaskType, task.NotificationDispatchTaskType} {
		queued, enqueueErr := producer.EnqueueContext(ctx, asynq.NewTask(kind, payloads[kind]), asynq.Retention(time.Minute), asynq.MaxRetry(0))
		require.NoError(t, enqueueErr)
		replayIDs = append(replayIDs, queued.ID)
	}
	worker, err = f.start("integration restarted task", f.binaryDir, env, binary, "task", "--conf", taskConfig)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		runtimeRequireAlive(t, worker)
		for _, id := range replayIDs {
			info, taskErr := inspector.GetTaskInfo("default", id)
			require.NoError(t, taskErr)
			if info.State != asynq.TaskStateCompleted {
				return false
			}
		}
		return true
	}, 20*time.Second, 100*time.Millisecond)
	require.Equal(t, initialRecipients, runtimeRecipientSnapshot(t, ctx, db, broadcastID, directID))
	require.Equal(t, after, runtimeDelivery(t, ctx, db, directID))
	runtimeStopProcess(t, f, worker)
	runtimeAutomaticRetry(t, ctx, f, db, client, endpoint, token, binary, taskConfig, env, users)
	// 保持真实 SSE 连接直到 API 停止，以验证流清理先于 HTTP 关停等待。 / Keep SSE open during API shutdown to verify stream cleanup does not deadlock HTTP shutdown.
	runtimeStopProcess(t, f, api)
	select {
	case streamErr := <-streamDone:
		require.NoError(t, streamErr)
	case <-time.After(3 * time.Second):
		t.Fatal("API shutdown did not close the active SSE connection")
	}
}

// 只在临时数据库注入首次失败，观察持久 outbox 的一分钟退避重试，不手动重投或推进时间。 / Observe durable automatic retry with real time and processes.
func runtimeAutomaticRetry(t *testing.T, ctx context.Context, f *fixture, db *pgx.Conn, client *http.Client, endpoint, token, binary, configDir string, env []string, recipients int) {
	t.Helper()
	messageID := runtimeSendMessage(t, ctx, client, endpoint, token, map[string]any{"targetAll": true})
	_, err := db.Exec(ctx, `CREATE SEQUENCE e2e_broadcast_attempt;
CREATE FUNCTION e2e_fail_first_broadcast() RETURNS trigger LANGUAGE plpgsql AS $body$
BEGIN
  IF NEW.message_id = `+strconv.FormatUint(uint64(messageID), 10)+` AND nextval('e2e_broadcast_attempt') = 1 THEN
    RAISE EXCEPTION 'M0-08 test-only transient insert failure';
  END IF;
  RETURN NEW;
END
$body$;
CREATE TRIGGER e2e_fail_first_broadcast BEFORE INSERT ON internal_message_recipients
FOR EACH ROW EXECUTE FUNCTION e2e_fail_first_broadcast();`)
	require.NoError(t, err)
	var outboxID uint64
	require.NoError(t, db.QueryRow(ctx, "SELECT max(id) FROM cdn_outbox WHERE type='INTERNAL_FANOUT'").Scan(&outboxID))
	require.NotZero(t, outboxID)
	require.Equal(t, "PENDING", runtimeOutbox(t, ctx, db, outboxID).status, "the committed intent must be pending before worker startup")
	worker, err := f.start("integration automatic-retry task", f.binaryDir, env, binary, "task", "--conf", configDir)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		runtimeRequireAlive(t, worker)
		state := runtimeOutbox(t, ctx, db, outboxID)
		return state.status == "RETRY" && state.attempts == 1 && state.lastError == "NOTIFICATION_DELIVERY_FAILED"
	}, 15*time.Second, 100*time.Millisecond)
	require.Zero(t, runtimeRecipientCount(t, ctx, db, messageID), "the failed broadcast must not create recipients")
	require.Eventually(t, func() bool {
		runtimeRequireAlive(t, worker)
		return runtimeRecipientCount(t, ctx, db, messageID) == recipients
	}, 75*time.Second, 100*time.Millisecond)
	require.Eventually(t, func() bool {
		state := runtimeOutbox(t, ctx, db, outboxID)
		return state.status == "SUCCEEDED" && state.attempts == 2
	}, 5*time.Second, 100*time.Millisecond)
	var attempts int
	require.NoError(t, db.QueryRow(ctx, "SELECT last_value FROM e2e_broadcast_attempt").Scan(&attempts))
	require.Equal(t, recipients+1, attempts, "one failed write followed by one successful write per recipient")
	_, err = db.Exec(ctx, `DROP TRIGGER e2e_fail_first_broadcast ON internal_message_recipients;
DROP FUNCTION e2e_fail_first_broadcast(); DROP SEQUENCE e2e_broadcast_attempt;`)
	require.NoError(t, err)
	// M2-05 / R-TASK-01: a real worker finalizes the deadline and reliably fans out one alert.
	var expiredID uint64
	require.NoError(t, db.QueryRow(ctx, `INSERT INTO cdn_outbox(type,event_key,payload_ciphertext,status,attempts,next_attempt_at,first_failed_at,last_error,revision,created_at,updated_at) VALUES('MAIL','test-only-m205-deadline','test-only-never-decrypt','RETRY',5,now(),now()-interval '24 hours','SMTP_DELIVERY_FAILED',1,now(),now()) RETURNING id`).Scan(&expiredID))
	_, err = db.Exec(ctx, `INSERT INTO cdn_system_task(id,outbox_id,idempotency_key,name,type,depends_on,created_at,updated_at) VALUES($1,$1,'test-only-m205-deadline','test-only-M205-deadline','MAIL','[]',now(),now())`, expiredID)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		runtimeRequireAlive(t, worker)
		return runtimeOutbox(t, ctx, db, expiredID).status == "FAILED"
	}, 15*time.Second, 100*time.Millisecond)
	alertKey := fmt.Sprintf("task-failed:%d", expiredID)
	require.Eventually(t, func() bool {
		var sent int
		err := db.QueryRow(ctx, `SELECT count(*) FROM cdn_outbox WHERE event_key=$1 AND status='SUCCEEDED'`, alertKey).Scan(&sent)
		require.NoError(t, err)
		return sent == 1
	}, 15*time.Second, 100*time.Millisecond)
	var alertRecipients int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM internal_message_recipients r JOIN internal_messages m ON m.id=r.message_id WHERE m.title='后台任务执行失败' AND m.content=$1`, fmt.Sprintf("任务 %d 已达到 24 小时重试期限，请在后台任务页查看。", expiredID)).Scan(&alertRecipients))
	require.Positive(t, alertRecipients)
	runtimeStopProcess(t, f, worker)
}

type runtimeDeliveryState struct {
	id, attempts int
	status       string
}

type runtimeOutboxState struct {
	status, lastError string
	attempts          int
}

func runtimeOutbox(t *testing.T, ctx context.Context, db *pgx.Conn, id uint64) runtimeOutboxState {
	t.Helper()
	var state runtimeOutboxState
	require.NoError(t, db.QueryRow(ctx, "SELECT status,attempts,last_error FROM cdn_outbox WHERE id=$1", id).Scan(&state.status, &state.attempts, &state.lastError))
	return state
}

// 两个显式进程必须在 Redis 尚不可用时先拒绝未执行迁移，且不能自行创建业务表。 / Both roles reject pending migrations before Redis startup without creating business tables.
func runtimeRejectPendingMigrations(t *testing.T, ctx context.Context, binary, configDir string, env []string, dsn string) {
	t.Helper()
	for _, role := range []string{"api", "task"} {
		deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
		command := exec.CommandContext(deadline, binary, role, "--conf", configDir)
		command.Dir, command.Env = filepath.Dir(binary), env
		command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
		command.WaitDelay = time.Second
		output, err := command.CombinedOutput()
		expired := deadline.Err()
		cancel()
		require.Error(t, err, "%s must refuse an unmigrated database", role)
		require.NoError(t, expired, "%s must reject migrations before its deadline", role)
		require.True(t, strings.Contains(string(output), "pending migrations"), "%s must report pending migrations", role)
	}
	db, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close(context.Background())) }()
	var tables int
	require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema='public'").Scan(&tables))
	require.Zero(t, tables, "rejected startup must leave the new database unchanged")
}

// 迁移失败只输出脱敏后的末尾诊断，不暴露临时连接串或测试密钥。 / Keep only redacted trailing diagnostics on migration failure.
func runtimeMigrate(t *testing.T, ctx context.Context, binary, configDir string, env []string, dsn string) {
	t.Helper()
	command := exec.CommandContext(ctx, binary, "migrate", "--conf", configDir)
	command.Dir, command.Env = filepath.Dir(binary), env
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = 5 * time.Second
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	err := command.Run()
	diagnostic := strings.NewReplacer(dsn, "[redacted]", fakePassword, "[redacted]", fakeDatabasePassword, "[redacted]", fakeSigningKey, "[redacted]").Replace(output.String())
	lines := strings.Split(diagnostic, "\n")
	if len(lines) > 30 {
		lines = lines[len(lines)-30:]
	}
	require.NoError(t, err, "migration diagnostic: %s", strings.Join(lines, "\n"))
}

func runtimeDelivery(t *testing.T, ctx context.Context, db *pgx.Conn, messageID uint32) runtimeDeliveryState {
	t.Helper()
	var state runtimeDeliveryState
	require.NoError(t, db.QueryRow(ctx, "SELECT id, status, COALESCE(attempts,0) FROM sys_notification_deliveries WHERE related_id=$1", messageID).Scan(&state.id, &state.status, &state.attempts))
	return state
}

func runtimeRecipientCount(t *testing.T, ctx context.Context, db *pgx.Conn, messageID uint32) int {
	t.Helper()
	var count int
	require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM internal_message_recipients WHERE message_id=$1", messageID).Scan(&count))
	return count
}

func runtimeRecipientSnapshot(t *testing.T, ctx context.Context, db *pgx.Conn, first, second uint32) string {
	t.Helper()
	var snapshot string
	require.NoError(t, db.QueryRow(ctx, `SELECT json_agg(json_build_array(id, message_id, recipient_user_id) ORDER BY id)::text
FROM internal_message_recipients WHERE message_id IN ($1,$2)`, first, second).Scan(&snapshot))
	return snapshot
}

func runtimeSendMessage(t *testing.T, ctx context.Context, client *http.Client, endpoint, token string, recipient map[string]any) uint32 {
	t.Helper()
	recipient["type"], recipient["title"], recipient["content"] = "NOTIFICATION", "M0-08 test-only message", "M0-08 test-only content"
	var response struct {
		MessageID uint32 `json:"messageId"`
	}
	runtimeJSON(t, ctx, client, http.MethodPost, endpoint+"/api/admin/v1/internal-message/send", recipient, http.Header{"Authorization": {"Bearer " + token}}, &response)
	require.NotZero(t, response.MessageID)
	return response.MessageID
}

// 凭据只在内存中组装，不输出 HTTP 头、请求体或令牌。 / Keep credentials in memory and never print headers, request bodies or tokens.
func runtimeLogin(t *testing.T, ctx context.Context, client *http.Client, cache *redis.Client, endpoint string) (string, uint32) {
	t.Helper()
	var captcha struct {
		ID string `json:"captchaId"`
	}
	runtimeJSON(t, ctx, client, http.MethodGet, endpoint+"/api/admin/v1/captcha", nil, nil, &captcha)
	require.NotEmpty(t, captcha.ID)
	keys, err := cache.Keys(ctx, "*:captcha:"+captcha.ID).Result()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	answer, err := cache.Get(ctx, keys[0]).Result()
	require.NoError(t, err)
	encoded, err := utilcrypto.AesEncrypt([]byte(fakePassword), utilcrypto.DefaultAESKey, nil)
	require.NoError(t, err)
	var login struct {
		Token string `json:"access_token"`
	}
	runtimeJSON(t, ctx, client, http.MethodPost, endpoint+"/api/admin/v1/login", map[string]any{
		"grant_type": "password", "client_type": "admin", "username": "admin", "password": base64.StdEncoding.EncodeToString(encoded),
	}, http.Header{"X-Captcha-Id": {captcha.ID}, "X-Captcha-Value": {answer}}, &login)
	if login.Token == "" {
		t.Fatal("real login returned no access token")
	}
	var profile struct {
		ID uint32 `json:"id"`
	}
	runtimeJSON(t, ctx, client, http.MethodGet, endpoint+"/api/admin/v1/me", nil, http.Header{"Authorization": {"Bearer " + login.Token}}, &profile)
	require.NotZero(t, profile.ID)
	return login.Token, profile.ID
}

func runtimeJSON(t *testing.T, ctx context.Context, client *http.Client, method, endpoint string, value any, headers http.Header, target any) {
	t.Helper()
	var body io.Reader
	if value != nil {
		encoded, err := json.Marshal(value)
		require.NoError(t, err)
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	require.NoError(t, err)
	if headers != nil {
		request.Header = headers.Clone()
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	require.NoError(t, err)
	defer func() { require.NoError(t, response.Body.Close()) }()
	require.Equal(t, http.StatusOK, response.StatusCode, "real HTTP endpoint must succeed")
	require.NoError(t, json.NewDecoder(io.LimitReader(response.Body, 1024*1024)).Decode(target))
}

func runtimeStreamIDs(body io.Reader) (<-chan uint32, <-chan error) {
	ids, done := make(chan uint32, 16), make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(body)
		for scanner.Scan() {
			data, ok := strings.CutPrefix(scanner.Text(), "data:")
			if !ok {
				continue
			}
			var event struct {
				MessageID uint32 `json:"messageId"`
			}
			if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &event); err != nil {
				done <- err
				return
			}
			if event.MessageID != 0 {
				ids <- event.MessageID
			}
		}
		done <- scanner.Err()
	}()
	return ids, done
}

func runtimeAwaitEvents(t *testing.T, ids <-chan uint32, done <-chan error, expected ...uint32) {
	t.Helper()
	wanted := map[uint32]bool{}
	for _, id := range expected {
		wanted[id] = true
	}
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	for len(wanted) > 0 {
		select {
		case id := <-ids:
			delete(wanted, id)
		case err := <-done:
			require.NoError(t, err)
			t.Fatal("SSE closed before both worker-generated messages arrived")
		case <-timeout.C:
			t.Fatal("same-origin SSE did not receive both worker-generated messages")
		}
	}
}

func runtimeRequireAlive(t *testing.T, process *child) {
	t.Helper()
	select {
	case <-process.exited:
		t.Fatalf("%s exited before verification", process.name)
	default:
	}
}

func runtimeStopProcess(t *testing.T, f *fixture, process *child) {
	t.Helper()
	runtimeRequireAlive(t, process)
	require.NoError(t, process.cmd.Process.Signal(syscall.SIGTERM))
	select {
	case <-process.exited:
		require.True(t, process.cmd.ProcessState.Success(), "%s must exit cleanly", process.name)
	case <-time.After(8 * time.Second):
		t.Fatalf("%s did not stop gracefully", process.name)
	}
	for index, candidate := range f.children {
		if candidate == process {
			f.children = append(f.children[:index], f.children[index+1:]...)
			break
		}
	}
}

func runtimeFreeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	return address
}

func runtimeOccupiedAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, listener.Close()) })
	return listener.Addr().String()
}

// 真实依赖由 testcontainers 管理，发布端口仅绑定回环，测试结束始终回收。 / Testcontainers owns real dependencies with loopback-only bindings and unconditional cleanup.
func runtimeContainer(t *testing.T, ctx context.Context, image, port string, env map[string]string, command []string) string {
	t.Helper()
	setup, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	endpoint := network.MustParsePort(port + "/tcp")
	request := testcontainers.ContainerRequest{
		Image: image, Env: env, Cmd: command, ExposedPorts: []string{port + "/tcp"},
		HostConfigModifier: func(host *container.HostConfig) {
			host.PortBindings = network.PortMap{endpoint: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
		},
		WaitingFor: wait.ForListeningPort(port + "/tcp"),
	}
	if strings.HasPrefix(image, "postgres:") {
		request.Tmpfs = map[string]string{"/var/lib/postgresql/data": "rw,size=512m"}
		request.WaitingFor = wait.ForLog("database system is ready to accept connections").WithOccurrence(2)
	}
	instance, err := testcontainers.GenericContainer(setup, testcontainers.GenericContainerRequest{ContainerRequest: request, Started: true})
	if instance != nil {
		t.Cleanup(func() {
			cleanup, stop := context.WithTimeout(context.Background(), 20*time.Second)
			defer stop()
			require.NoError(t, instance.Terminate(cleanup))
		})
	}
	require.NoError(t, err)
	ports, err := instance.Ports(setup)
	require.NoError(t, err)
	require.Len(t, ports[endpoint], 1)
	require.Equal(t, "127.0.0.1", ports[endpoint][0].HostIP.String())
	return net.JoinHostPort("127.0.0.1", ports[endpoint][0].HostPort)
}
