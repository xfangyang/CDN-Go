//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

// M2-06: actual independently running master API/task and M1 license service, PostgreSQL and Redis.
func TestM206RuntimeLicenseCrossProcess_R_LIC_03_05(t *testing.T) {
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	f := &fixture{root: root, temp: t.TempDir()}
	var runID [12]byte
	_, err = rand.Read(runID[:])
	require.NoError(t, err)
	f.runID = hex.EncodeToString(runID[:])
	defer func() { require.NoError(t, f.cleanup()) }()
	buildCtx, stop := context.WithTimeout(t.Context(), 5*time.Minute)
	err = f.prepareBinaries(buildCtx)
	stop()
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	env, err := f.prepareMasterAuth(append(cleanEnvironment(), "CDN_GO_CRYPTO_KEY="+fakeSigningKey))
	require.NoError(t, err)
	binary := filepath.Join(f.binaryDir, "cdn-master")
	deps, err := f.prepareDependencies(ctx, binary, env)
	require.NoError(t, err)
	api, err := f.start("M2-06 master api", f.binaryDir, env, binary, "api", "--conf", deps.configDir)
	require.NoError(t, err)
	require.NoError(t, waitFrontend(ctx, api, apiURL+"/api/admin/v1/captcha", f.masterTLS.Roots))
	require.NoError(t, f.bootstrapMasterPassword(ctx, apiURL, deps.redisAddr))
	require.NoError(t, f.seedMasterLicense(ctx, deps.dsn))
	require.NoError(t, f.startProductionProcesses(ctx, deps, env))
	db, err := pgx.Connect(ctx, deps.dsn)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close(context.Background())) }()
	center, err := pgx.Connect(ctx, f.licenseDSN)
	require.NoError(t, err)
	defer func() { require.NoError(t, center.Close(context.Background())) }()
	cache := redis.NewClient(&redis.Options{Addr: deps.redisAddr})
	defer func() { require.NoError(t, cache.Close()) }()
	client := f.masterHTTPClient(5 * time.Second)
	defer client.CloseIdleConnections()
	token, _ := runtimeLogin(t, ctx, client, cache, apiURL)
	headers := http.Header{"Authorization": {"Bearer " + token}}
	var status struct {
		LicenseID  string `json:"licenseId"`
		Generation string `json:"bindingGeneration"`
		Runtime    struct {
			Mode string `json:"mode"`
		}
		Deployment string `json:"deploymentId"`
	}
	code, err := masterJSON(ctx, client, "POST", apiURL+"/api/admin/v1/license-runtime/check", map[string]any{}, headers, &status)
	require.NoError(t, err)
	require.Equal(t, 200, code)
	require.Equal(t, "LICENSE_RUN_MODE_FULL", status.Runtime.Mode)
	inspector := asynq.NewInspector(asynq.RedisClientOpt{Addr: deps.redisAddr, DB: 1})
	defer func() { require.NoError(t, inspector.Close()) }()
	require.Eventually(t, func() bool { servers, e := inspector.Servers(); return e == nil && len(servers) > 0 }, 20*time.Second, 100*time.Millisecond)
	var worker *child
	for _, c := range f.children {
		if c.name == "master task" {
			worker = c
		}
	}
	require.NotNil(t, worker)
	args := append([]string{}, worker.cmd.Args[1:]...)
	runtimeStopProcess(t, f, worker)
	message := runtimeSendMessage(t, ctx, client, apiURL, token, map[string]any{"recipientUserId": 1})
	var outboxID uint64
	require.NoError(t, db.QueryRow(ctx, "SELECT id FROM cdn_outbox WHERE type='INTERNAL_FANOUT' ORDER BY id DESC LIMIT 1").Scan(&outboxID))
	_, err = center.Exec(ctx, "UPDATE lic_licenses SET status='SUSPENDED' WHERE id=$1", status.LicenseID)
	require.NoError(t, err)
	code, err = masterJSON(ctx, client, "POST", apiURL+"/api/admin/v1/license-runtime/check", map[string]any{}, headers, nil)
	require.NoError(t, err)
	require.Equal(t, 400, code)
	code, err = masterJSON(ctx, client, "POST", apiURL+"/api/admin/v1/user-groups", map[string]any{"data": map[string]any{"name": "TEST ONLY must not exist"}}, headers, nil)
	require.NoError(t, err)
	require.Equal(t, 403, code)
	worker, err = f.start("M2-06 resumed worker", f.binaryDir, env, binary, args...)
	require.NoError(t, err)
	require.EventuallyWithT(t, func(check *assert.CollectT) {
		runtimeRequireAlive(t, worker)
		var state, last string
		var attempts int
		err := db.QueryRow(ctx, "SELECT status,last_error,attempts FROM cdn_outbox WHERE id=$1", outboxID).Scan(&state, &last, &attempts)
		require.NoError(check, err)
		require.Equal(check, "PENDING", state)
		require.Equal(check, "LICENSE_READ_ONLY", last)
		require.Zero(check, attempts)
	}, 20*time.Second, 100*time.Millisecond)
	require.Zero(t, runtimeRecipientCount(t, ctx, db, message))
	_, err = center.Exec(ctx, "UPDATE lic_licenses SET status='ACTIVE' WHERE id=$1", status.LicenseID)
	require.NoError(t, err)
	code, err = masterJSON(ctx, client, "POST", apiURL+"/api/admin/v1/license-runtime/check", map[string]any{}, headers, &status)
	require.NoError(t, err)
	require.Equal(t, 200, code)
	require.Eventually(t, func() bool { return runtimeRecipientCount(t, ctx, db, message) == 1 }, 20*time.Second, 100*time.Millisecond, "the task resumes without restarting API or worker")
	// A multi-generation catch-up succeeds with the original credential, then an explicit release revokes it.
	_, err = center.Exec(ctx, "UPDATE lic_bindings SET generation=generation+2 WHERE deployment_id=$1;", status.Deployment)
	require.NoError(t, err)
	_, err = center.Exec(ctx, "UPDATE lic_licenses SET binding_generation=binding_generation+2 WHERE id=$1", status.LicenseID)
	require.NoError(t, err)
	code, err = masterJSON(ctx, client, "POST", apiURL+"/api/admin/v1/license-runtime/check", map[string]any{}, headers, &status)
	require.NoError(t, err)
	require.Equal(t, 200, code)
	require.Equal(t, "3", status.Generation)
	_, err = center.Exec(ctx, "UPDATE lic_bindings SET released_at=now() WHERE deployment_id=$1", status.Deployment)
	require.NoError(t, err)
	code, err = masterJSON(ctx, client, "POST", apiURL+"/api/admin/v1/license-runtime/check", map[string]any{}, headers, nil)
	require.NoError(t, err)
	require.Equal(t, 400, code)
	code, err = masterJSON(ctx, client, "GET", apiURL+"/api/admin/v1/license-runtime", nil, headers, &status)
	require.NoError(t, err)
	require.Equal(t, 200, code)
	require.Equal(t, "LICENSE_RUN_MODE_READ_ONLY", status.Runtime.Mode)
	var events int
	require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM cdn_license_event").Scan(&events))
	require.GreaterOrEqual(t, events, 5)
	// Stored state contains neither the activation code nor plaintext instance material.
	var grant []byte
	require.NoError(t, db.QueryRow(ctx, "SELECT signed_grant FROM cdn_license_runtime WHERE id=1").Scan(&grant))
	var envelope map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(grant, &envelope))
	require.NotContains(t, string(grant), f.masterActivationCode)
}
