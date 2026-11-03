//go:build integration && m405_review

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type m405LivePoint struct {
	PointID      string         `json:"pointId"`
	InstallToken string         `json:"installToken"`
	Runtime      map[string]int `json:"runtime"`
}

type m405LiveState struct {
	GroupID             string          `json:"groupId"`
	PolicyID            string          `json:"policyId"`
	TargetID            string          `json:"targetId"`
	Points              []m405LivePoint `json:"points"`
	ProcessesRegistered bool            `json:"processesRegistered"`
	ProtocolsDone       []string        `json:"protocolsDone"`
	RestartVerified     bool            `json:"restartVerified"`
	RouteStage          string          `json:"routeStage"`
	BandwidthStage      string          `json:"bandwidthStage"`
	BandwidthDuplicate  bool            `json:"bandwidthDuplicateVerified"`
}

type m405LiveTarget struct {
	ID, NodeID, NodeIPID, PolicyID, State, RoundID, Revision, DNSStatus string
	PauseReasons                                                        []string
	DesiredPaused, AppliedPaused, Pending                               bool
}

// M4-05: two real Linux monitor processes use the signed artifact, TLS/HMAC,
// persisted assignments and batches. Failure/recovery go through the actual
// reliable task process and native DNS protocol fixture, never direct SQL writes.
func TestM405LiveMonitorProcessesAndDNS(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
	defer cancel()
	root := filepath.Clean(os.Getenv("CDN_M405_SOURCE_ROOT"))
	require.True(t, filepath.IsAbs(root))
	final := filepath.Clean(os.Getenv("CDN_M405_FINAL_DIR"))
	require.True(t, filepath.IsAbs(final))
	require.Equal(t, "M4-05-final", filepath.Base(final))
	ui := filepath.Join(final, "ui")
	_, err := os.Stat(filepath.Join(ui, "live-monitor-success.json"))
	require.ErrorIs(t, err, os.ErrNotExist, "use the read-only reuse checks after this scenario has passed")
	var deps m405BrowserDependencies
	m405ReadPrivateJSON(t, filepath.Join(final, "ui-dependencies.json"), &deps)
	var runtime map[string]string
	m405ReadPrivateJSON(t, filepath.Join(ui, "runtime.json"), &runtime)
	require.Equal(t, "https://localhost:7832", runtime["apiURL"])
	require.Equal(t, "https://m405-master.test:7834", runtime["monitorPublicURL"])
	var public struct {
		NodeID       string   `json:"nodeId"`
		TargetIDs    []string `json:"targetIds"`
		ProbeAddress string   `json:"probeAddress"`
	}
	m405ReadPrivateJSON(t, filepath.Join(final, "ui-data.json"), &public)
	require.Equal(t, "192.168.0.50", public.ProbeAddress)
	var probe struct {
		CAFile    string `json:"probe_ca_file"`
		Host      string `json:"host"`
		Path      string `json:"path"`
		HTTPPort  int    `json:"httpPort"`
		HTTPSPort int    `json:"httpsPort"`
		TCPPort   int    `json:"tcpPort"`
	}
	m405ReadPrivateJSON(t, filepath.Join(ui, "probe-config.json"), &probe)
	roots := x509.NewCertPool()
	ca, err := os.ReadFile(runtime["masterCAFile"])
	require.NoError(t, err)
	require.True(t, roots.AppendCertsFromPEM(ca))
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second}
	cache := redis.NewClient(&redis.Options{Addr: deps.RedisAddress})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	login, status, err := masterLogin(ctx, client, cache, runtime["apiURL"], "admin", runtime["username"], runtime["password"])
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	require.False(t, login.MustChange)
	require.NotEmpty(t, login.Token)
	headers := http.Header{"Authorization": {"Bearer " + login.Token}}
	call := func(method, path string, body, out any) {
		status, err := masterJSON(ctx, client, method, runtime["apiURL"]+path, body, headers, out)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, status, "%s %s", method, path)
	}
	setGate := func(enabled bool) {
		var settings struct{ Revision string }
		call(http.MethodGet, "/api/admin/v1/monitor-settings", nil, &settings)
		call(http.MethodPut, "/api/admin/v1/monitor-settings", map[string]any{"revision": settings.Revision, "updateMask": "dnsAutoSwitchEnabled", "data": map[string]any{"dnsAutoSwitchEnabled": enabled}}, nil)
	}
	db, err := pgx.Connect(ctx, deps.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close(context.Background())) })
	statePath := filepath.Join(ui, "live-monitor-state.json")
	var state m405LiveState
	if _, err := os.Stat(statePath); err == nil {
		m405ReadPrivateJSON(t, statePath, &state)
	} else {
		require.ErrorIs(t, err, os.ErrNotExist)
		for _, id := range public.TargetIDs {
			var target m405LiveTarget
			call(http.MethodGet, "/api/admin/v1/monitor-targets/"+id, nil, &target)
			if target.NodeID == public.NodeID && (target.NodeIPID == "0" || target.NodeIPID == "") {
				state.TargetID, state.PolicyID = target.ID, target.PolicyID
				break
			}
		}
		require.NotEmpty(t, state.TargetID)
		require.NotEmpty(t, state.PolicyID)
		m405WritePrivateJSON(t, statePath, state)
	}
	if state.ProcessesRegistered && state.RestartVerified && len(state.ProtocolsDone) == 4 && state.RouteStage == "RECOVERED" && state.BandwidthStage == "RECOVERED" && state.BandwidthDuplicate {
		// The protocol/restart and target-state checkpoints already passed.
		// Resume only their existing projection tail. The separate native-effects
		// supplement verifies the retained group's missing external DNS evidence.
		materialPath := filepath.Join(ui, "monitor-process-material.json")
		command := exec.CommandContext(ctx, "python3", filepath.Join(root, "scripts/tests/m405_monitor_process.py"), "stop", "--material", materialPath)
		require.NoError(t, command.Run(), "keep the original two producers stopped")
		m405FinishProjectionTail(t, ctx, db, ui, state, deps.RunID)
		return
	}
	if state.RouteStage == "FROZEN" {
		// Retry only the unfinished reopen. Freeze before producers resume so
		// an older failed run's true/nil EnabledAt cannot bypass the new edge.
		setGate(false)
	}
	if state.GroupID == "" {
		var group struct{ ID string }
		call(http.MethodPost, "/api/admin/v1/monitor-groups", map[string]any{"data": map[string]any{"name": "M405 live " + deps.RunID, "minimumValidPoints": 2, "failureRatio": 1}}, &group)
		state.GroupID = group.ID
		m405WritePrivateJSON(t, statePath, state)
	}
	for len(state.Points) < 2 {
		var point struct{ ID, Revision string }
		call(http.MethodPost, "/api/admin/v1/monitor-points", map[string]any{"data": map[string]any{
			"name": fmt.Sprintf("M405 live %s point %d", deps.RunID, len(state.Points)+1), "regionLabel": "TEST ONLY local Linux",
			"enabled": true, "groupIds": []string{state.GroupID}, "heartbeatIntervalSeconds": 1, "pollIntervalSeconds": 1, "requestTimeoutMs": 3000, "concurrency": 2,
		}}, &point)
		state.Points = append(state.Points, m405LivePoint{PointID: point.ID, Runtime: map[string]int{"heartbeat_interval_seconds": 1, "poll_interval_seconds": 1, "request_timeout_ms": 3000, "concurrency": 2}})
		m405WritePrivateJSON(t, statePath, state)
	}
	if !state.ProcessesRegistered {
		for i := range state.Points {
			if state.Points[i].InstallToken != "" {
				continue
			}
			var point struct{ ID, Revision string }
			call(http.MethodGet, "/api/admin/v1/monitor-points/"+state.Points[i].PointID, nil, &point)
			var material struct {
				Ready bool
				Token string `json:"installToken"`
			}
			call(http.MethodPost, "/api/admin/v1/monitor-points/"+point.ID+"/installation", map[string]any{"id": point.ID, "revision": point.Revision, "version": "1.0.0-test-only", "validForSeconds": 600}, &material)
			require.True(t, material.Ready)
			require.True(t, len(material.Token) > 30)
			state.Points[i].InstallToken = material.Token
			m405WritePrivateJSON(t, statePath, state)
		}
	}
	artifact := filepath.Join(ui, "test-only-monitor-artifacts", "1.0.0-test-only", "cdn-monitor-linux-amd64")
	artifactBytes, err := os.ReadFile(artifact)
	require.NoError(t, err)
	artifactHash := sha256.Sum256(artifactBytes)
	masterCA := filepath.Join(ui, "master-tls", "test-only-ca.pem")
	caBytes, err := os.ReadFile(masterCA)
	require.NoError(t, err)
	block, _ := pem.Decode(caBytes)
	require.NotNil(t, block)
	caHash := sha256.Sum256(block.Bytes)
	materialPath := filepath.Join(ui, "monitor-process-material.json")
	m405WritePrivateJSON(t, materialPath, map[string]any{
		"schema": 1, "runId": deps.RunID, "probeAddress": public.ProbeAddress, "masterUrl": runtime["monitorPublicURL"],
		"masterCaFile": masterCA, "masterCaSha256": hex.EncodeToString(caHash[:]), "probeCaFile": probe.CAFile,
		"artifactFile": artifact, "artifactSha256": hex.EncodeToString(artifactHash[:]), "artifactVersion": "1.0.0-test-only", "points": state.Points,
	})
	runner := func(action string) {
		command := exec.CommandContext(ctx, "python3", filepath.Join(root, "scripts/tests/m405_monitor_process.py"), action, "--material", materialPath)
		output, err := command.CombinedOutput()
		if err != nil {
			// Runner output is deliberately stable/sanitized, but never relay it
			// through an assertion that might also print private input metadata.
			require.NoError(t, os.WriteFile(filepath.Join(ui, "live-monitor-runner-error.log"), output, 0600))
			t.Fatalf("M4-05 Linux monitor %s failed; inspect its private task report", action)
		}
	}
	if state.ProcessesRegistered {
		runner("resume")
	} else {
		runner("register")
		state.ProcessesRegistered = true
		m405WritePrivateJSON(t, statePath, state)
	}
	t.Cleanup(func() {
		command := exec.Command("python3", filepath.Join(root, "scripts/tests/m405_monitor_process.py"), "stop", "--material", materialPath)
		require.NoError(t, command.Run(), "always stop only this run's owned monitor processes")
	})
	var pointIDs []uint64
	for _, point := range state.Points {
		id, err := strconv.ParseUint(point.PointID, 10, 64)
		require.NoError(t, err)
		pointIDs = append(pointIDs, id)
	}
	setPolicy := func(protocol string, port int, action string) {
		var policy struct{ Revision string }
		call(http.MethodGet, "/api/admin/v1/monitor-policies/"+state.PolicyID, nil, &policy)
		path, host, expected := "", "", 0
		if protocol == "HTTP" || protocol == "HTTPS" {
			path, host, expected = probe.Path, probe.Host, http.StatusOK
		}
		call(http.MethodPut, "/api/admin/v1/monitor-policies/"+state.PolicyID, map[string]any{
			"id": state.PolicyID, "revision": policy.Revision,
			"updateMask": "enabled,protocol,port,path,host,expectedStatus,timeoutMs,intervalSeconds,consecutiveThreshold,action,groupIds",
			"data": map[string]any{"enabled": true, "protocol": protocol, "port": port, "path": path, "host": host, "expectedStatus": expected,
				"timeoutMs": 1000, "intervalSeconds": 3, "consecutiveThreshold": 2, "action": action, "groupIds": []string{state.GroupID}},
		}, nil)
	}
	waitRound := func(protocol string, after time.Time) {
		require.Eventually(t, func() bool {
			var count int
			err := db.QueryRow(ctx, `SELECT count(*) FROM (SELECT r.round_id FROM cdn_monitor_result r JOIN cdn_monitor_round ro ON ro.id=r.round_id WHERE r.target_id=$1 AND r.point_id=ANY($2::bigint[]) AND r.created_at>$3 AND r.receipt='ACCEPTED' AND r.result_json->>'success'='true' AND ro.snapshot_json->'assignment'->>'protocol'=$4 GROUP BY r.round_id HAVING count(DISTINCT r.point_id)=2) q`, state.TargetID, pointIDs, after, protocol).Scan(&count)
			return err == nil && count > 0
		}, 35*time.Second, 300*time.Millisecond, "two assigned Linux processes must report real %s success for one current round", protocol)
	}
	for _, check := range []struct {
		protocol string
		port     int
	}{{"HTTP", probe.HTTPPort}, {"HTTPS", probe.HTTPSPort}, {"TCP", probe.TCPPort}, {"PING", 0}} {
		if slices.Contains(state.ProtocolsDone, check.protocol) {
			continue
		}
		start := time.Now()
		setPolicy(check.protocol, check.port, "NONE")
		waitRound(check.protocol, start)
		state.ProtocolsDone = append(state.ProtocolsDone, check.protocol)
		m405WritePrivateJSON(t, statePath, state)
		t.Logf("two real Linux processes completed current %s assignments", check.protocol)
	}
	// Preserve the same registered point rows and encrypted identities on restart.
	if !state.RestartVerified {
		var installationsBefore []string
		rows, err := db.Query(ctx, `SELECT installation_id FROM cdn_monitor_point WHERE id=ANY($1::bigint[]) ORDER BY id`, pointIDs)
		require.NoError(t, err)
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			installationsBefore = append(installationsBefore, id)
		}
		require.NoError(t, rows.Err())
		rows.Close()
		require.Len(t, installationsBefore, 2)
		runner("stop")
		runner("snapshot")
		start := time.Now()
		runner("resume")
		waitRound("PING", start)
		rows, err = db.Query(ctx, `SELECT installation_id FROM cdn_monitor_point WHERE id=ANY($1::bigint[]) ORDER BY id`, pointIDs)
		require.NoError(t, err)
		var installationsAfter []string
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			installationsAfter = append(installationsAfter, id)
		}
		require.NoError(t, rows.Err())
		rows.Close()
		require.Len(t, installationsAfter, 2)
		require.True(t, fmt.Sprint(installationsBefore) == fmt.Sprint(installationsAfter), "restart must reuse the original two stable identities")
		state.RestartVerified = true
		m405WritePrivateJSON(t, statePath, state)
		t.Log("original two monitor installations preserved across stop and resume")
	}
	control := func(httpStatus int) {
		status, err := masterJSON(ctx, client, http.MethodPost, "http://127.0.0.1:7836/__m405_control", map[string]any{"runId": deps.RunID, "operation": "probe-state", "value": map[string]any{"httpStatus": httpStatus, "httpsStatus": http.StatusOK, "tcpOpen": true}}, nil, nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, status)
	}
	getTarget := func() m405LiveTarget {
		var target m405LiveTarget
		call(http.MethodGet, "/api/admin/v1/monitor-targets/"+state.TargetID, nil, &target)
		return target
	}
	if state.RouteStage == "" {
		setGate(true)
		setPolicy("HTTP", probe.HTTPPort, "PAUSE")
		control(http.StatusServiceUnavailable)
		require.Eventually(t, func() bool {
			v := getTarget()
			return v.DesiredPaused && v.AppliedPaused && !v.Pending && v.DNSStatus == "VERIFIED"
		}, 45*time.Second, 400*time.Millisecond, "failure target must reach a verified DNS status")
		state.RouteStage = "FAILED"
		m405WritePrivateJSON(t, statePath, state)
		t.Log("availability failure target reached verified DNS status")
	}
	if state.RouteStage == "FAILED" {
		setGate(false)
		control(http.StatusOK)
		require.Eventually(t, func() bool { v := getTarget(); return !v.DesiredPaused && v.AppliedPaused && v.Pending }, 35*time.Second, 400*time.Millisecond, "disabled gate keeps the last applied route while qualified recovery changes only desired state")
		state.RouteStage = "FROZEN"
		m405WritePrivateJSON(t, statePath, state)
	}
	if state.RouteStage == "FROZEN" {
		setGate(true)
		require.Eventually(t, func() bool {
			v := getTarget()
			return !v.DesiredPaused && !v.AppliedPaused && !v.Pending && v.DNSStatus == "VERIFIED"
		}, 45*time.Second, 400*time.Millisecond, "reopened gate converges current recovery to verified DNS using fresh valid results")
		state.RouteStage = "RECOVERED"
		m405WritePrivateJSON(t, statePath, state)
		t.Log("closed gate froze applied target state; reopening reached verified DNS status")
	}

	// R-MON-04: controlled wire frames prove real TLS/HMAC callback wiring.
	// They are not presented as measurements taken from a physical host.
	type bandwidth struct {
		Revision, LimitBps, SampledAt             string
		ConsecutiveThreshold                      *uint32
		ConsecutiveExceeded, ConsecutiveRecovered uint32
		Paused                                    bool
	}
	getBandwidth := func() bandwidth {
		var value bandwidth
		call(http.MethodGet, "/api/admin/v1/monitor-bandwidth/"+public.NodeID, nil, &value)
		return value
	}
	var identity struct {
		RunID      string `json:"runId"`
		NodeID     string `json:"nodeId"`
		Credential []byte `json:"credential"`
	}
	m405ReadPrivateJSON(t, filepath.Join(ui, "node-agent-private.json"), &identity)
	defer clear(identity.Credential)
	require.Equal(t, deps.RunID, identity.RunID)
	require.Equal(t, public.NodeID, identity.NodeID)
	require.Equal(t, agentproto.CredentialBytes, len(identity.Credential), "retained Agent credential must have the expected length")
	nodeID, err := agentproto.ParseID(identity.NodeID)
	require.NoError(t, err)
	var activeTargets int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM cdn_monitor_target WHERE node_id=$1 AND deleted_at IS NULL AND NOT withdrawn`, nodeID).Scan(&activeTargets))
	require.Equal(t, 1, activeTargets, "shared bandwidth fixture monitors only this node's main IP")
	otherTargets := func() string {
		var value string
		require.NoError(t, db.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id::text,'revision',revision::text,'policy',policy_id::text,'failures',consecutive_failures,'successes',consecutive_successes,'availability',availability_paused,'bandwidth',bandwidth_paused) ORDER BY id)::text,'[]') FROM cdn_monitor_target WHERE node_id<>$1`, nodeID).Scan(&value))
		return value
	}
	otherBefore := otherTargets()
	sendHeartbeat := func(raw []byte) {
		nonce, e := agentproto.NewNonce()
		require.NoError(t, e)
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		signature, e := agentproto.Sign(agentproto.Request{NodeID: nodeID, Method: http.MethodPost, Path: "/agent/v1/heartbeat", Timestamp: stamp, Nonce: nonce, Body: raw}, identity.Credential)
		require.NoError(t, e)
		request, e := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(runtime["masterCommunicationURL"], "/")+"/agent/v1/heartbeat", bytes.NewReader(raw))
		require.NoError(t, e)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set(agentproto.HeaderNodeID, identity.NodeID)
		request.Header.Set(agentproto.HeaderTimestamp, stamp)
		request.Header.Set(agentproto.HeaderNonce, nonce)
		request.Header.Set(agentproto.HeaderSignature, signature)
		response, e := client.Do(request)
		require.NoError(t, e)
		_, readErr := io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
		closeErr := response.Body.Close()
		require.NoError(t, readErr)
		require.NoError(t, closeErr)
		require.Equal(t, http.StatusOK, response.StatusCode, "controlled signed Agent heartbeat must use the real communication route")
	}
	frame := func(tx float64) []byte {
		rx := 0.0
		raw, e := agentproto.Encode(&agentpb.HeartbeatRequest{AgentVersion: "1.0.0-test-only", OpenrestyVersion: "1.29.9.1", Capabilities: []string{"config-v1"}, SupportedSchemaVersions: []uint32{1}, Metrics: &agentpb.Metrics{SampledAt: timestamppb.New(time.Now().UTC()), BootId: "00000000-0000-4000-8000-000000000405", NetworkReceivedBps: &rx, NetworkSentBps: &tx, NetworkIntervalMs: 1000}})
		require.NoError(t, e)
		return raw
	}
	lastOver := filepath.Join(ui, "controlled-agent-last-over-limit.json")
	if state.BandwidthStage == "" {
		bw := getBandwidth()
		require.Equal(t, "10000000", bw.LimitBps)
		if bw.ConsecutiveThreshold == nil || *bw.ConsecutiveThreshold != 2 {
			call(http.MethodPut, "/api/admin/v1/monitor-bandwidth/"+public.NodeID, map[string]any{"nodeId": public.NodeID, "revision": bw.Revision, "updateMask": "consecutiveThreshold", "data": map[string]any{"consecutiveThreshold": 2}}, nil)
		}
		for i := 0; i < 40 && !getBandwidth().Paused; i++ {
			raw := frame(11_000_000)
			require.NoError(t, os.WriteFile(lastOver, raw, 0600))
			sendHeartbeat(raw)
			time.Sleep(250 * time.Millisecond)
		}
		bw = getBandwidth()
		require.True(t, bw.Paused)
		require.Equal(t, uint32(2), bw.ConsecutiveExceeded)
		require.Eventually(t, func() bool {
			v := getTarget()
			return v.DesiredPaused && v.AppliedPaused && !v.Pending && v.DNSStatus == "VERIFIED" && slices.Contains(v.PauseReasons, "BANDWIDTH")
		}, 40*time.Second, 400*time.Millisecond)
		state.BandwidthStage = "PAUSED"
		m405WritePrivateJSON(t, statePath, state)
		t.Log("two qualified controlled TX frames traversed actual Agent HTTP and reached a verified paused target")
	}
	if !state.BandwidthDuplicate {
		raw, e := os.ReadFile(lastOver)
		require.NoError(t, e)
		before := getBandwidth()
		sendHeartbeat(raw)
		after := getBandwidth()
		require.Equal(t, before, after, "fresh HMAC nonce does not turn the same TX sample into a new observation")
		state.BandwidthDuplicate = true
		m405WritePrivateJSON(t, statePath, state)
	}
	if state.BandwidthStage == "PAUSED" {
		for i := 0; i < 40 && getBandwidth().Paused; i++ {
			sendHeartbeat(frame(10_000_000))
			time.Sleep(250 * time.Millisecond)
		}
		bw := getBandwidth()
		require.False(t, bw.Paused)
		require.Equal(t, uint32(2), bw.ConsecutiveRecovered)
		require.Eventually(t, func() bool {
			v := getTarget()
			return !v.DesiredPaused && !v.AppliedPaused && !v.Pending && v.DNSStatus == "VERIFIED" && !slices.Contains(v.PauseReasons, "BANDWIDTH")
		}, 40*time.Second, 400*time.Millisecond)
		state.BandwidthStage = "RECOVERED"
		m405WritePrivateJSON(t, statePath, state)
		t.Log("TX equal to the limit reached a verified recovered target; repeated sample did not advance counters")
	}
	require.Equal(t, otherBefore, otherTargets(), "controlled node-wide TX cannot change another node's policy or counters")
	runner("stop")
	m405FinishProjectionTail(t, ctx, db, ui, state, deps.RunID)
}

func m405FinishProjectionTail(t *testing.T, ctx context.Context, db *pgx.Conn, ui string, state m405LiveState, runID string) {
	t.Helper()
	var nextProjection time.Time
	require.NoError(t, db.QueryRow(ctx, `SELECT COALESCE(max(o.next_attempt_at),now()) FROM cdn_system_task s JOIN cdn_outbox o ON o.id=s.outbox_id WHERE s.type IN ('MONITOR_PROJECT','ES_PROJECT') AND o.status<>'SUCCEEDED'`).Scan(&nextProjection))
	drainWait := max(45*time.Second, time.Until(nextProjection)+time.Minute)
	require.LessOrEqual(t, drainWait, 18*time.Minute, "retained retries must finish within the explicit review budget")
	t.Logf("producers stopped; awaiting original projection retry deadlines for at most %s", drainWait.Round(time.Second))
	require.Eventually(t, func() bool {
		var pending int
		return db.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM cdn_monitor_result WHERE es_index='') +
			(SELECT count(*) FROM cdn_system_task s JOIN cdn_outbox o ON o.id=s.outbox_id
			 WHERE s.type IN ('MONITOR_PROJECT','ES_PROJECT') AND o.status<>'SUCCEEDED')`).Scan(&pending) == nil && pending == 0
	}, drainWait, time.Second)
	m405WritePrivateJSON(t, filepath.Join(ui, "live-monitor-success.json"), map[string]any{"runId": runID, "targetId": state.TargetID, "pointIds": []string{state.Points[0].PointID, state.Points[1].PointID}, "protocols": []string{"HTTP", "HTTPS", "TCP", "PING"}, "identityPreserved": true, "failureTargetVerified": true, "closedGateRecoveryTargetFrozen": true, "reopenedGateRecoveryTargetVerified": true, "controlledAgentTXIngress": true, "bandwidthDuplicateFrozen": state.BandwidthDuplicate, "bandwidthEqualityRecovery": state.BandwidthStage == "RECOVERED", "monitorProcessesStopped": true, "esProjectionTasksSucceeded": true, "receiptScope": "physical protocols, restart, target status and projection; native effects have a separate receipt"})
	t.Log("two owned Linux processes completed four real protocols, identity-preserving restart and target-state checkpoints; producers stopped and native effect evidence is recorded separately")
}

func m405ReadPrivateJSON(t *testing.T, path string, out any) {
	t.Helper()
	info, err := os.Lstat(path)
	require.NoError(t, err)
	require.True(t, info.Mode().IsRegular())
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	defer clear(raw)
	require.NoError(t, json.Unmarshal(raw, out))
}
