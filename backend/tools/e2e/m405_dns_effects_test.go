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
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/pkg/agentproto"
	keycrypto "cdn-go/pkg/crypto"
	"cdn-go/pkg/dnsprovider"
	"cdn-go/pkg/monitorproto"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type m405NativeEffects struct {
	RunID         string                            `json:"runId"`
	Zones         map[string]string                 `json:"zones"`
	Records       map[string]m405NativeEffectRecord `json:"records"`
	Creates       uint64                            `json:"creates"`
	Updates       uint64                            `json:"updates"`
	Deletes       uint64                            `json:"deletes"`
	Reads         uint64                            `json:"reads"`
	WriteAttempts uint64                            `json:"writeAttempts"`
}

type m405NativeEffectRecord struct {
	ID      string `json:"id"`
	ZoneID  string `json:"zone_id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
	TTL     int64  `json:"ttl"`
	Proxied bool   `json:"proxied"`
}

type m405EffectDNSState struct {
	ID, DesiredGeneration, WrittenGeneration, ReadbackGeneration, TaskID uint64
	RecordKey, FQDN, Operation, ProviderRecordID, LastError              string
	Desired, Applied                                                     json.RawMessage
}

type m405EffectLog struct {
	ID, ConfigurationVersion, TargetRevision uint64
	Event, DNSStatus                         string
	TaskIDs                                  []uint64
}

type m405EffectEvidence struct {
	Log                        m405EffectLog        `json:"switchLog"`
	DNSBefore                  []m405EffectDNSState `json:"dnsBefore"`
	DNSAfter                   []m405EffectDNSState `json:"dnsAfter"`
	NativeBefore               m405NativeEffects    `json:"nativeBefore"`
	NativeAfter                m405NativeEffects    `json:"nativeAfter"`
	Readback                   []dnsprovider.Record `json:"nativeReadback"`
	SelectedNodeID, SelectedIP string
	BaselineInventorySource    string `json:"baselineInventorySource,omitempty"`
	Source                     string `json:"readbackSource"`
}

type m405EffectRoute struct{ NodeID, IP, RecordKey, Role string }

type m405EffectLineConfiguration struct {
	Group   struct{ ID, Name, ResolveLabel string }
	Members []struct {
		IP            string
		Available     bool
		Configuration struct {
			NodeID, NodeIPID, DNSLine, Role string
			Enabled                         bool
			Weight                          uint32
		}
	}
	Targets []struct {
		RootDomainID, Domain, Provider string
		DNSLines                       []string
		Weights                        bool
	}
}

// The exact result is saved before POST so interrupted batches can be retried
// without inventing a new checked_at or conflicting with their committed half.
type m405ControlledEffectRound struct {
	RoundID  uint64            `json:"roundId"`
	Phase    string            `json:"phase"`
	Success  bool              `json:"success"`
	Result   *wire.ProbeResult `json:"result"`
	Receipts map[string]string `json:"receipts"`
}

type m405DNSEffectsState struct {
	RunID, TargetID, NodeID, PolicyID, Stage, RecordKey string
	PointIDs                                            []uint64
	OriginalResultIDs                                   []uint64
	OriginalResultsSHA256, IdentitiesSHA256             string
	OriginalSuccessSHA256, OriginalStateSHA256          string
	InitialMaxRoundID, InitialMaxLogID, StartLogID      uint64
	InitialNative, NativeBefore                         m405NativeEffects
	DNSBefore                                           m405EffectDNSState // Legacy singular checkpoint field; never reinterpret it as a before-image.
	InitialDNSInventory, DNSInventoryBefore             []m405EffectDNSState
	LineMembersSHA256                                   string
	FrozenNative                                        m405NativeEffects
	FrozenRecoveryLogID                                 uint64
	Rounds                                              []m405ControlledEffectRound
	Evidence                                            map[string]m405EffectEvidence
}

type m405DNSEffectsHarness struct {
	t                               *testing.T
	ctx                             context.Context
	db                              *pgx.Conn
	client                          *http.Client
	api, comm                       string
	headers                         http.Header
	ui, path                        string
	state                           m405DNSEffectsState
	credentials                     map[uint64][]byte
	agentID                         uint64
	agentKey                        []byte
	provider                        dnsprovider.Provider
	lineGroupID, rootDomainID, fqdn string
	primary, backup                 m405EffectRoute
}

// R-MON-03/04/06, R-LINE-02/03, R-DNS-07: supplement the missing native effects in
// the retained group. These are CONTROLLED signed monitor results and Agent TX
// frames, not new physical HTTP probes or host bandwidth measurements. The
// original two Linux programs' four-protocol/restart evidence is preserved.
func TestM405SupplementalNativeDNSEffects(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Minute)
	defer cancel()
	final := filepath.Clean(os.Getenv("CDN_M405_FINAL_DIR"))
	require.True(t, filepath.IsAbs(final))
	require.Equal(t, "M4-05-final", filepath.Base(final))
	ui := filepath.Join(final, "ui")
	_, err := os.Lstat(filepath.Join(ui, "dns-effects-success.json"))
	require.ErrorIs(t, err, os.ErrNotExist, "completed effects are verified read-only, never replayed")
	var deps m405BrowserDependencies
	m405ReadPrivateJSON(t, filepath.Join(final, "ui-dependencies.json"), &deps)
	parsed, err := url.Parse(deps.DSN)
	require.NoError(t, err)
	require.Equal(t, "postgres", parsed.Scheme)
	require.Equal(t, "127.0.0.1", parsed.Hostname())
	require.Equal(t, "/cdn_go_m405_ui", parsed.Path)
	var runtime map[string]string
	m405ReadPrivateJSON(t, filepath.Join(ui, "runtime.json"), &runtime)
	require.Equal(t, "https://localhost:7832", runtime["apiURL"])
	require.Equal(t, "https://127.0.0.1:7834/", runtime["masterCommunicationURL"])
	var live m405LiveState
	m405ReadPrivateJSON(t, filepath.Join(ui, "live-monitor-state.json"), &live)
	require.True(t, live.ProcessesRegistered && live.RestartVerified)
	require.ElementsMatch(t, []string{"HTTP", "HTTPS", "TCP", "PING"}, live.ProtocolsDone)
	require.Len(t, live.Points, 2)
	var history struct {
		RunID string `json:"runId"`
	}
	m405ReadPrivateJSON(t, filepath.Join(ui, "live-monitor-success.json"), &history)
	require.Equal(t, deps.RunID, history.RunID)
	var public struct{ RunID, NodeID, BackupNodeID, ProbeAddress, LineGroupID, RootDomainID, ReferencesFile string }
	m405ReadPrivateJSON(t, filepath.Join(final, "ui-data.json"), &public)
	require.Equal(t, deps.RunID, public.RunID)
	require.Equal(t, filepath.Join(ui, "references.json"), public.ReferencesFile)
	var references struct{ RunID, LineGroupID, RootDomainID string }
	m405ReadPrivateJSON(t, public.ReferencesFile, &references)
	require.Equal(t, public.RunID, references.RunID)
	require.Equal(t, public.LineGroupID, references.LineGroupID)
	require.Equal(t, public.RootDomainID, references.RootDomainID)
	ca, err := os.ReadFile(runtime["masterCAFile"])
	require.NoError(t, err)
	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM(ca))
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	cache := redis.NewClient(&redis.Options{Addr: deps.RedisAddress})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	login, status, err := masterLogin(ctx, client, cache, runtime["apiURL"], "admin", runtime["username"], runtime["password"])
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	require.False(t, login.MustChange)
	require.NotEmpty(t, login.Token)
	db, err := pgx.Connect(ctx, deps.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close(context.Background())) })
	_, err = db.Exec(ctx, "SET default_transaction_read_only=on")
	require.NoError(t, err, "all writes in this supplement must traverse supported HTTP routes")
	h := &m405DNSEffectsHarness{t: t, ctx: ctx, db: db, client: client, api: runtime["apiURL"], comm: strings.TrimRight(runtime["masterCommunicationURL"], "/"), headers: http.Header{"Authorization": {"Bearer " + login.Token}}, ui: ui, path: filepath.Join(ui, "dns-effects-state.json"), credentials: map[uint64][]byte{}}
	defer func() {
		for _, key := range h.credentials {
			clear(key)
		}
		clear(h.agentKey)
	}()
	h.provider, err = dnsprovider.New(dnsprovider.Config{Provider: "cloudflare", Credentials: map[string]string{"api_token": "FAKE_M405_EFFECTS_READONLY"}, HTTPClient: &http.Client{Transport: m405EffectsNativeTransport{}, Timeout: 5 * time.Second}})
	require.NoError(t, err)
	h.lineGroupID, h.rootDomainID = public.LineGroupID, public.RootDomainID
	h.loadLineRoutes(public.NodeID, public.BackupNodeID, public.ProbeAddress)
	if _, err := os.Lstat(h.path); err == nil {
		m405ReadPrivateJSON(t, h.path, &h.state)
		require.Equal(t, deps.RunID, h.state.RunID)
		require.Equal(t, live.TargetID, h.state.TargetID)
		require.Equal(t, public.NodeID, h.state.NodeID)
	} else {
		require.ErrorIs(t, err, os.ErrNotExist)
		h.state = m405DNSEffectsState{RunID: deps.RunID, TargetID: live.TargetID, NodeID: public.NodeID, PolicyID: live.PolicyID, Stage: "BASELINE", RecordKey: "line:" + public.LineGroupID + ":" + public.RootDomainID + ":DEFAULT:" + public.NodeID + ":0", Evidence: map[string]m405EffectEvidence{}}
		for _, point := range live.Points {
			id, e := monitorproto.ParseID(point.PointID)
			require.NoError(t, e)
			h.state.PointIDs = append(h.state.PointIDs, id)
		}
		require.NoError(t, db.QueryRow(ctx, "SELECT COALESCE(max(id),0) FROM cdn_monitor_round").Scan(&h.state.InitialMaxRoundID))
		h.state.InitialMaxLogID = h.maxLogID()
		rows, e := db.Query(ctx, "SELECT id FROM cdn_monitor_result ORDER BY id")
		require.NoError(t, e)
		for rows.Next() {
			var id uint64
			require.NoError(t, rows.Scan(&id))
			h.state.OriginalResultIDs = append(h.state.OriginalResultIDs, id)
		}
		require.NoError(t, rows.Err())
		rows.Close()
		require.Len(t, h.state.OriginalResultIDs, 85, "the authoritative original physical-process history contains exactly 85 committed facts")
		h.state.OriginalResultsSHA256 = h.resultDigest()
		h.state.IdentitiesSHA256 = h.identityDigest()
		h.state.OriginalSuccessSHA256 = m405EffectFileDigest(t, filepath.Join(ui, "live-monitor-success.json"))
		h.state.OriginalStateSHA256 = m405EffectFileDigest(t, filepath.Join(ui, "live-monitor-state.json"))
		h.state.InitialNative = h.nativeSnapshot()
		require.Empty(t, h.state.InitialNative.Records, "start only from the retained route already withdrawn by the original physical-failure phase")
		h.state.InitialDNSInventory = h.dnsInventory()
		h.save()
	}
	require.Len(t, h.state.PointIDs, 2)
	require.Len(t, h.state.OriginalResultIDs, 85, "resume must preserve the same original 85 facts")
	if h.state.LineMembersSHA256 == "" {
		h.state.LineMembersSHA256 = h.lineMembersDigest()
		h.save()
	}
	keys, err := keycrypto.LoadKeyringFile(filepath.Join(ui, "master-test-only-keys.json"))
	require.NoError(t, err)
	for _, id := range h.state.PointIDs {
		var sealed, hash string
		require.NoError(t, db.QueryRow(ctx, "SELECT credential_ciphertext,credential_hash FROM cdn_monitor_point WHERE id=$1 AND enabled AND deleted_at IS NULL", id).Scan(&sealed, &hash))
		key, e := keys.Open(monitorproto.CredentialAAD(id), sealed)
		require.NoError(t, e)
		require.Equal(t, monitorproto.CredentialBytes, len(key), "decrypted monitor credential must have the expected length")
		require.True(t, monitorproto.CredentialHash(key) == hash, "original encrypted point identity must validate")
		h.credentials[id] = key
	}
	var node struct {
		RunID, NodeID string
		Credential    []byte
	}
	m405ReadPrivateJSON(t, filepath.Join(ui, "node-agent-private.json"), &node)
	require.Equal(t, deps.RunID, node.RunID)
	require.Equal(t, h.state.NodeID, node.NodeID)
	h.agentID, err = agentproto.ParseID(node.NodeID)
	require.NoError(t, err)
	require.Equal(t, agentproto.CredentialBytes, len(node.Credential), "retained Agent credential must have the expected length")
	h.agentKey = node.Credential
	var policy struct {
		Protocol, Action     string
		ConsecutiveThreshold uint32
		GroupIDs             []string
	}
	h.admin(http.MethodGet, "/api/admin/v1/monitor-policies/"+h.state.PolicyID, nil, &policy)
	require.Equal(t, "HTTP", policy.Protocol)
	require.Equal(t, "PAUSE", policy.Action)
	require.Equal(t, uint32(2), policy.ConsecutiveThreshold)
	require.Equal(t, []string{live.GroupID}, policy.GroupIDs)
	var bw struct {
		LimitBps             string
		ConsecutiveThreshold *uint32
	}
	h.admin(http.MethodGet, "/api/admin/v1/monitor-bandwidth/"+h.state.NodeID, nil, &bw)
	require.Equal(t, "10000000", bw.LimitBps)
	require.NotNil(t, bw.ConsecutiveThreshold)
	require.Equal(t, uint32(2), *bw.ConsecutiveThreshold)
	var originalBootID string
	require.NoError(t, db.QueryRow(ctx, "SELECT boot_id FROM cdn_monitor_bandwidth WHERE node_id=$1", h.state.NodeID).Scan(&originalBootID))
	require.Equal(t, "00000000-0000-4000-8000-000000000405", originalBootID, "controlled TX must continue the same boot sequence")
	h.preserveHistory()
	// The saved group contains an enabled PRIMARY and an enabled BACKUP. A
	// qualified main failure legitimately publishes the backup. A resumed,
	// already verified baseline is acknowledged read-only, without new frames.
	if h.state.Stage == "BASELINE" {
		h.state.StartLogID = h.state.InitialMaxLogID
		h.state.NativeBefore = h.state.InitialNative
		h.state.DNSInventoryBefore = h.state.InitialDNSInventory
		h.save()
		h.setGate(true)
		h.drive(false, func() bool {
			v := h.target()
			_, found := h.verifiedLog([]string{"FAILED"})
			return v.DesiredPaused && v.AppliedPaused && !v.Pending && v.DNSStatus == "VERIFIED" && found
		}, nil)
		h.verifyEffect("availabilityFailureBackupBaseline", []string{"FAILED"}, true, true)
		h.state.Stage = "AVAILABILITY_PAUSED"
		h.save()
		t.Log("existing controlled failure baseline verified: backup published once while the main IP stayed withdrawn")
	}
	if h.state.Stage == "AVAILABILITY_PAUSED" {
		h.state.NativeBefore = h.nativeSnapshot()
		h.state.StartLogID = h.maxLogID()
		h.state.Stage = "FREEZE_REQUESTED"
		h.save()
	}
	if h.state.Stage == "FREEZE_REQUESTED" {
		h.setGate(false)
		h.drive(true, func() bool { v := h.target(); return !v.DesiredPaused && v.AppliedPaused && v.Pending }, nil)
		h.state.FrozenNative = h.nativeSnapshot()
		h.unchangedNative(h.state.NativeBefore, h.state.FrozenNative)
		require.NoError(t, db.QueryRow(ctx, "SELECT id FROM cdn_monitor_switch_log WHERE target_id=$1 AND id>$2 AND event='RECOVERED' AND NOT desired_paused ORDER BY id DESC LIMIT 1", h.state.TargetID, h.state.StartLogID).Scan(&h.state.FrozenRecoveryLogID))
		h.state.Stage = "RECOVERY_FROZEN"
		h.save()
		t.Log("closed gate accepted controlled current recovery while native records and every write/effect counter stayed unchanged")
	}
	if h.state.Stage == "RECOVERY_FROZEN" {
		h.beginEffect("RECOVERY_REQUESTED")
	}
	if h.state.Stage == "RECOVERY_REQUESTED" {
		h.setGate(true)
		h.finishEffect("availabilityRecovery", []string{"RECOVERED", "RECONCILE"}, false, nil)
		h.state.Stage = "AVAILABILITY_RECOVERED"
		h.save()
	}
	if h.state.Stage == "AVAILABILITY_RECOVERED" {
		h.beginEffect("BANDWIDTH_PAUSE_REQUESTED")
	}
	if h.state.Stage == "BANDWIDTH_PAUSE_REQUESTED" {
		h.finishEffect("bandwidthWithdrawal", []string{"BANDWIDTH"}, true, func() {
			if !h.bandwidthPaused() {
				h.sendTX(11_000_000)
			}
		})
		h.state.Stage = "BANDWIDTH_PAUSED"
		h.save()
	}
	if h.state.Stage == "BANDWIDTH_PAUSED" {
		h.beginEffect("BANDWIDTH_RECOVERY_REQUESTED")
	}
	if h.state.Stage == "BANDWIDTH_RECOVERY_REQUESTED" {
		h.finishEffect("bandwidthRecovery", []string{"BANDWIDTH_RECOVERED"}, false, func() {
			if h.bandwidthPaused() {
				h.sendTX(10_000_000)
			}
		})
		h.state.Stage = "EFFECTS_VERIFIED"
		h.save()
	}
	require.Equal(t, "EFFECTS_VERIFIED", h.state.Stage)
	h.preserveHistory()
	require.Eventually(t, func() bool {
		var pending int
		require.NoError(t, db.QueryRow(ctx, "SELECT (SELECT count(*) FROM cdn_monitor_result WHERE es_index='')+(SELECT count(*) FROM cdn_system_task s JOIN cdn_outbox o ON o.id=s.outbox_id WHERE s.type IN ('MONITOR_PROJECT','ES_PROJECT') AND o.status<>'SUCCEEDED')").Scan(&pending))
		return pending == 0
	}, 90*time.Second, time.Second, "only the new controlled facts' ordinary projection tail remains")
	h.writeCheckpoint(filepath.Join(ui, "dns-effects-success.json"), map[string]any{"schema": 2, "runId": h.state.RunID, "targetId": h.state.TargetID, "pointIds": h.state.PointIDs, "evidenceKind": "CONTROLLED_SIGNED_MONITOR_RESULTS_AND_AGENT_TX", "routingContract": "original PRIMARY/BACKUP membership; paused main selects backup and recovered main selects primary", "primary": h.primary, "backup": h.backup, "lineMembersSHA256": h.state.LineMembersSHA256, "physicalProbesReplayed": false, "originalResultCount": len(h.state.OriginalResultIDs), "originalResultsSHA256": h.state.OriginalResultsSHA256, "identitiesSHA256": h.state.IdentitiesSHA256, "originalSuccessSHA256": h.state.OriginalSuccessSHA256, "originalStateSHA256": h.state.OriginalStateSHA256, "closedGateNativeEffectsUnchanged": true, "frozenRecoveryLogId": h.state.FrozenRecoveryLogID, "controlledRounds": h.state.Rounds, "effects": h.state.Evidence, "projectionTasksSucceeded": true})
	t.Log("three missing native DNS effects verified through real TLS/HMAC ingress, outbox tasks, provider writes and independent native GETs; original physical evidence preserved")
}

func (h *m405DNSEffectsHarness) save() {
	h.t.Helper()
	h.writeCheckpoint(h.path, h.state)
}
func (h *m405DNSEffectsHarness) writeCheckpoint(path string, value any) {
	h.t.Helper()
	raw, err := json.MarshalIndent(value, "", "  ")
	require.NoError(h.t, err)
	defer clear(raw)
	file, err := os.CreateTemp(h.ui, ".dns-effects-state-*")
	require.NoError(h.t, err)
	_, writeErr := file.Write(append(raw, '\n'))
	syncErr := file.Sync()
	closeErr := file.Close()
	if err = errors.Join(writeErr, syncErr, closeErr); err != nil {
		require.NoError(h.t, os.Remove(file.Name()))
		require.NoError(h.t, err)
	}
	require.NoError(h.t, os.Rename(file.Name(), path), "atomically retain the checkpoint, exact wire batch or completion receipt")
}
func (h *m405DNSEffectsHarness) admin(method, path string, in, out any) {
	h.t.Helper()
	status, err := masterJSON(h.ctx, h.client, method, h.api+path, in, h.headers, out)
	require.NoError(h.t, err)
	require.Equal(h.t, http.StatusOK, status, "%s %s", method, path)
}
func (h *m405DNSEffectsHarness) target() m405LiveTarget {
	h.t.Helper()
	var out m405LiveTarget
	h.admin(http.MethodGet, "/api/admin/v1/monitor-targets/"+h.state.TargetID, nil, &out)
	return out
}
func (h *m405DNSEffectsHarness) setGate(enabled bool) {
	h.t.Helper()
	var settings struct {
		Revision             string
		DNSAutoSwitchEnabled *bool
	}
	h.admin(http.MethodGet, "/api/admin/v1/monitor-settings", nil, &settings)
	if settings.DNSAutoSwitchEnabled != nil && *settings.DNSAutoSwitchEnabled == enabled {
		return
	}
	h.admin(http.MethodPut, "/api/admin/v1/monitor-settings", map[string]any{"revision": settings.Revision, "updateMask": "dnsAutoSwitchEnabled", "data": map[string]any{"dnsAutoSwitchEnabled": enabled}}, nil)
}
func (h *m405DNSEffectsHarness) maxLogID() (out uint64) {
	h.t.Helper()
	require.NoError(h.t, h.db.QueryRow(h.ctx, "SELECT COALESCE(max(id),0) FROM cdn_monitor_switch_log").Scan(&out))
	return out
}
func (h *m405DNSEffectsHarness) lineConfiguration() m405EffectLineConfiguration {
	h.t.Helper()
	var out m405EffectLineConfiguration
	h.admin(http.MethodGet, "/api/admin/v1/line-groups/"+h.lineGroupID+"/configuration", nil, &out)
	return out
}
func (h *m405DNSEffectsHarness) loadLineRoutes(primaryID, backupID, primaryIP string) {
	h.t.Helper()
	configuration := h.lineConfiguration()
	require.Equal(h.t, h.lineGroupID, configuration.Group.ID)
	require.True(h.t, strings.HasPrefix(configuration.Group.Name, "FAKE_M405_"))
	require.NotEmpty(h.t, configuration.Group.ResolveLabel)
	h.fqdn = configuration.Group.ResolveLabel + ".example.test"
	require.Len(h.t, configuration.Members, 2, "the retained fixture has one original primary and one original backup")
	for _, member := range configuration.Members {
		input := member.Configuration
		require.True(h.t, input.Enabled)
		require.Contains(h.t, []string{"", "0"}, input.NodeIPID)
		require.Equal(h.t, "DEFAULT", input.DNSLine)
		require.Equal(h.t, uint32(1), input.Weight)
		route := m405EffectRoute{NodeID: input.NodeID, IP: member.IP, RecordKey: "line:" + h.lineGroupID + ":" + h.rootDomainID + ":DEFAULT:" + input.NodeID + ":0"}
		switch input.Role {
		case "LINE_MEMBER_ROLE_PRIMARY":
			require.Equal(h.t, primaryID, input.NodeID)
			require.Equal(h.t, primaryIP, member.IP)
			route.Role = "PRIMARY"
			h.primary = route
		case "LINE_MEMBER_ROLE_BACKUP":
			require.Equal(h.t, backupID, input.NodeID)
			route.Role = "BACKUP"
			h.backup = route
		default:
			h.t.Fatal("unexpected original line member role")
		}
	}
	require.Equal(h.t, primaryID, h.primary.NodeID)
	require.Equal(h.t, backupID, h.backup.NodeID)
	require.NotEmpty(h.t, h.backup.IP)
	require.NotEqual(h.t, h.primary.IP, h.backup.IP)
	require.Len(h.t, configuration.Targets, 1)
	target := configuration.Targets[0]
	require.Equal(h.t, h.rootDomainID, target.RootDomainID)
	require.Equal(h.t, "example.test", target.Domain)
	require.Equal(h.t, "cloudflare", target.Provider)
	require.Equal(h.t, []string{"DEFAULT"}, target.DNSLines)
	require.False(h.t, target.Weights)
}
func (h *m405DNSEffectsHarness) assertLineAvailability(paused bool) {
	h.t.Helper()
	configuration := h.lineConfiguration()
	require.Len(h.t, configuration.Members, 2)
	require.Equal(h.t, h.fqdn, configuration.Group.ResolveLabel+".example.test")
	for _, member := range configuration.Members {
		if member.Configuration.NodeID == h.primary.NodeID {
			require.Equal(h.t, h.primary.IP, member.IP)
			require.Equal(h.t, !paused, member.Available)
		} else {
			require.Equal(h.t, h.backup.NodeID, member.Configuration.NodeID)
			require.Equal(h.t, h.backup.IP, member.IP)
			require.True(h.t, member.Available)
		}
	}
	require.Equal(h.t, h.state.LineMembersSHA256, h.lineMembersDigest(), "monitor effects cannot change the original primary/backup membership")
}
func (h *m405DNSEffectsHarness) dnsInventory() []m405EffectDNSState {
	h.t.Helper()
	rows, err := h.db.Query(h.ctx, "SELECT id,record_key,fqdn,operation,desired_generation,written_generation,readback_generation,task_id,provider_record_id,last_error,desired_json,applied_json,root_domain_id::text,provider,zone_id,kind FROM cdn_dns_record_state WHERE record_key LIKE $1 ORDER BY record_key", "line:"+h.lineGroupID+":%")
	require.NoError(h.t, err)
	var states []m405EffectDNSState
	for rows.Next() {
		var state m405EffectDNSState
		var rootID, provider, zone, kind string
		require.NoError(h.t, rows.Scan(&state.ID, &state.RecordKey, &state.FQDN, &state.Operation, &state.DesiredGeneration, &state.WrittenGeneration, &state.ReadbackGeneration, &state.TaskID, &state.ProviderRecordID, &state.LastError, &state.Desired, &state.Applied, &rootID, &provider, &zone, &kind))
		require.Equal(h.t, h.rootDomainID, rootID)
		require.Equal(h.t, "cloudflare", provider)
		require.Equal(h.t, "FAKE_M405_ZONE", zone)
		require.Equal(h.t, "LINE_A", kind)
		require.Contains(h.t, []string{h.primary.RecordKey, h.backup.RecordKey}, state.RecordKey)
		require.Equal(h.t, h.fqdn, state.FQDN)
		route := h.primary
		if state.RecordKey == h.backup.RecordKey {
			route = h.backup
		}
		var desired dnsprovider.Record
		require.NoError(h.t, json.Unmarshal(state.Desired, &desired))
		require.Equal(h.t, []string{route.IP}, desired.Values)
		require.Equal(h.t, h.fqdn, desired.Name)
		require.Equal(h.t, "A", desired.Type)
		require.Equal(h.t, "DEFAULT", desired.Line)
		require.Equal(h.t, "FAKE_M405_ZONE", desired.ZoneID)
		require.Equal(h.t, int64(600), desired.TTL, "the fixture explicitly configured this TTL")
		states = append(states, state)
	}
	require.NoError(h.t, rows.Err())
	rows.Close()
	return states
}
func (h *m405DNSEffectsHarness) baselineRoundIDs() []uint64 {
	h.t.Helper()
	var ids []uint64
	for _, round := range h.state.Rounds {
		if round.Phase == "BASELINE" {
			require.False(h.t, round.Success)
			ids = append(ids, round.RoundID)
		}
	}
	require.GreaterOrEqual(h.t, len(ids), 2)
	return ids
}
func (h *m405DNSEffectsHarness) verifyHistoricalDNSTask(state m405EffectDNSState) {
	h.t.Helper()
	var stateID, generation uint64
	var operation, status string
	require.NoError(h.t, h.db.QueryRow(h.ctx, "SELECT t.state_id,t.generation,t.operation,o.status FROM cdn_dns_record_task t JOIN cdn_outbox o ON o.id=t.outbox_id WHERE t.outbox_id=$1", state.TaskID).Scan(&stateID, &generation, &operation, &status))
	require.Equal(h.t, state.ID, stateID)
	require.Equal(h.t, state.DesiredGeneration, generation)
	require.Equal(h.t, "DELETE", operation)
	require.Equal(h.t, "SUCCEEDED", status)
}
func (h *m405DNSEffectsHarness) verifyDNSTask(state m405EffectDNSState, log m405EffectLog, paused bool) {
	h.t.Helper()
	var stateID, generation, fenceConfiguration uint64
	var operation, status, rootID, provider, zone, fqdn string
	var fenceJSON []byte
	require.NoError(h.t, h.db.QueryRow(h.ctx, `SELECT t.state_id,t.generation,t.operation,o.status,t.root_domain_id_snapshot::text,t.provider_snapshot,t.zone_id_snapshot,t.fqdn,f.configuration_version,f.targets_json FROM cdn_dns_record_task t JOIN cdn_outbox o ON o.id=t.outbox_id JOIN cdn_monitor_dns_fence f ON f.outbox_id=t.outbox_id WHERE t.outbox_id=$1`, state.TaskID).Scan(&stateID, &generation, &operation, &status, &rootID, &provider, &zone, &fqdn, &fenceConfiguration, &fenceJSON))
	require.Equal(h.t, state.ID, stateID)
	require.Equal(h.t, state.DesiredGeneration, generation)
	require.Equal(h.t, state.Operation, operation)
	require.Equal(h.t, "SUCCEEDED", status)
	require.Equal(h.t, h.rootDomainID, rootID)
	require.Equal(h.t, "cloudflare", provider)
	require.Equal(h.t, "FAKE_M405_ZONE", zone)
	require.Equal(h.t, h.fqdn, fqdn)
	require.Equal(h.t, log.ConfigurationVersion, fenceConfiguration)
	var targets []struct {
		ID, Revision uint64
		Paused       bool
	}
	require.NoError(h.t, json.Unmarshal(fenceJSON, &targets))
	require.Len(h.t, targets, 1)
	require.Equal(h.t, h.state.TargetID, strconv.FormatUint(targets[0].ID, 10))
	require.Equal(h.t, log.TargetRevision, targets[0].Revision)
	require.Equal(h.t, paused, targets[0].Paused)
}
func (h *m405DNSEffectsHarness) nativeSnapshot() m405NativeEffects {
	h.t.Helper()
	var out m405NativeEffects
	status, err := masterJSON(h.ctx, h.client, http.MethodPost, "http://127.0.0.1:7836/__m405_control", map[string]any{"runId": h.state.RunID, "operation": "snapshot"}, nil, &out)
	require.NoError(h.t, err)
	require.Equal(h.t, http.StatusOK, status)
	require.Equal(h.t, h.state.RunID, out.RunID)
	require.Equal(h.t, "example.test", out.Zones["FAKE_M405_ZONE"])
	return out
}
func (h *m405DNSEffectsHarness) unchangedNative(before, after m405NativeEffects) {
	h.t.Helper()
	require.Equal(h.t, before.Records, after.Records)
	require.Equal(h.t, before.Creates, after.Creates)
	require.Equal(h.t, before.Updates, after.Updates)
	require.Equal(h.t, before.Deletes, after.Deletes)
	require.Equal(h.t, before.WriteAttempts, after.WriteAttempts)
}
func (h *m405DNSEffectsHarness) beginEffect(stage string) {
	h.t.Helper()
	h.state.NativeBefore = h.nativeSnapshot()
	h.state.DNSInventoryBefore = h.dnsInventory()
	require.Len(h.t, h.state.DNSInventoryBefore, 2, "both original member identities have native DNS history after baseline publication")
	h.state.StartLogID = h.maxLogID()
	h.state.Stage = stage
	h.save()
}
func (h *m405DNSEffectsHarness) verifiedLog(events []string) (m405EffectLog, bool) {
	h.t.Helper()
	var bad int
	require.NoError(h.t, h.db.QueryRow(h.ctx, "SELECT count(*) FROM cdn_monitor_switch_log WHERE target_id=$1 AND id>$2 AND dns_status IN ('NO_DNS_TARGET','NO_DNS_MEMBERSHIP')", h.state.TargetID, h.state.StartLogID).Scan(&bad))
	require.Zero(h.t, bad, "target flags never replace an actual owned DNS target")
	var log m405EffectLog
	var raw []byte
	err := h.db.QueryRow(h.ctx, "SELECT id,event,dns_status,configuration_version,target_revision,dns_task_ids FROM cdn_monitor_switch_log WHERE target_id=$1 AND id>$2 AND event=ANY($3::text[]) AND dns_status='VERIFIED' AND jsonb_array_length(COALESCE(dns_task_ids,'[]'::jsonb))>0 ORDER BY id LIMIT 1", h.state.TargetID, h.state.StartLogID, events).Scan(&log.ID, &log.Event, &log.DNSStatus, &log.ConfigurationVersion, &log.TargetRevision, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return log, false
	}
	require.NoError(h.t, err)
	require.NoError(h.t, json.Unmarshal(raw, &log.TaskIDs))
	var succeeded int
	require.NoError(h.t, h.db.QueryRow(h.ctx, "SELECT count(*) FROM cdn_outbox WHERE id=ANY($1::bigint[]) AND status='SUCCEEDED'", log.TaskIDs).Scan(&succeeded))
	return log, succeeded == len(log.TaskIDs)
}

func (h *m405DNSEffectsHarness) finishEffect(name string, events []string, paused bool, tx func()) {
	h.t.Helper()
	h.drive(true, func() bool {
		v := h.target()
		_, found := h.verifiedLog(events)
		return v.DesiredPaused == paused && v.AppliedPaused == paused && !v.Pending && v.DNSStatus == "VERIFIED" && found
	}, tx)
	h.verifyEffect(name, events, paused, false)
}

func (h *m405DNSEffectsHarness) verifyEffect(name string, events []string, paused, baseline bool) {
	h.t.Helper()
	log, found := h.verifiedLog(events)
	require.True(h.t, found)
	selected, outgoing := h.primary, h.backup
	if paused {
		selected, outgoing = h.backup, h.primary
	}
	states := h.dnsInventory()
	require.Len(h.t, states, 2)
	before := map[string]m405EffectDNSState{}
	for _, state := range h.state.DNSInventoryBefore {
		before[state.RecordKey] = state
	}
	var expectedTasks []uint64
	baselineSource := ""
	for _, state := range states {
		expectedOperation := "DELETE"
		if state.RecordKey == selected.RecordKey {
			expectedOperation = "UPSERT"
		}
		require.Equal(h.t, expectedOperation, state.Operation)
		require.Equal(h.t, state.DesiredGeneration, state.WrittenGeneration)
		require.Equal(h.t, state.DesiredGeneration, state.ReadbackGeneration)
		require.Empty(h.t, state.LastError)
		previous, exists := before[state.RecordKey]
		if baseline && state.RecordKey == outgoing.RecordKey {
			// This main-IP deletion was already proved by the original physical
			// failure. The first supplemental run saved its native counters but
			// did not save the PG inventory. Do not fabricate that missing image:
			// verify the unchanged historical terminal task and label the source.
			if exists {
				require.Equal(h.t, previous, state)
			} else {
				require.Equal(h.t, uint64(2), state.DesiredGeneration)
				var taskPredatesBaseline bool
				require.NoError(h.t, h.db.QueryRow(h.ctx, `SELECT t.created_at < min(r.received_at) FROM cdn_dns_record_task t CROSS JOIN cdn_monitor_result r WHERE t.outbox_id=$1 AND r.round_id=ANY($2::bigint[]) GROUP BY t.created_at`, state.TaskID, h.baselineRoundIDs()).Scan(&taskPredatesBaseline))
				require.True(h.t, taskPredatesBaseline)
				baselineSource = "saved native snapshot plus immutable pre-baseline main-IP terminal task and new first-generation backup task; no original PG before-image was recorded"
			}
			h.verifyHistoricalDNSTask(state)
			continue
		}
		if exists {
			require.Equal(h.t, previous.ID, state.ID)
			require.Equal(h.t, previous.DesiredGeneration+1, state.DesiredGeneration, "each changed member object must advance exactly one generation")
			require.NotEqual(h.t, previous.TaskID, state.TaskID)
		} else {
			require.True(h.t, baseline, "only initial backup publication may add a state")
			require.Equal(h.t, selected.RecordKey, state.RecordKey)
			require.Equal(h.t, uint64(1), state.DesiredGeneration)
			var taskFollowsBaseline bool
			require.NoError(h.t, h.db.QueryRow(h.ctx, `SELECT t.created_at > min(r.received_at) FROM cdn_dns_record_task t CROSS JOIN cdn_monitor_result r WHERE t.outbox_id=$1 AND r.round_id=ANY($2::bigint[]) GROUP BY t.created_at`, state.TaskID, h.baselineRoundIDs()).Scan(&taskFollowsBaseline))
			require.True(h.t, taskFollowsBaseline, "first-generation backup publication must originate from these saved controlled failure rounds")
		}
		expectedTasks = append(expectedTasks, state.TaskID)
		h.verifyDNSTask(state, log, paused)
	}
	require.ElementsMatch(h.t, expectedTasks, log.TaskIDs, "the verified switch must account for every changed member object and no unrelated task")
	expectedCount := 2
	if baseline {
		expectedCount = 1
	}
	require.Len(h.t, log.TaskIDs, expectedCount)
	actual, err := h.provider.ListRecords(h.ctx, dnsprovider.Zone{Provider: "cloudflare", ID: "FAKE_M405_ZONE", Name: "example.test"}, dnsprovider.RecordFilter{Name: h.fqdn, Type: "A", Line: "DEFAULT"})
	require.NoError(h.t, err, "independent read uses the real provider adapter and native GET protocol")
	after := h.nativeSnapshot()
	nativeBefore := h.state.NativeBefore
	require.GreaterOrEqual(h.t, after.Reads, nativeBefore.Reads+uint64(expectedCount)+1, "all task readbacks plus the independent native GET must be observed")
	require.Equal(h.t, nativeBefore.Updates, after.Updates)
	require.Equal(h.t, nativeBefore.Creates+1, after.Creates)
	deleteDelta := uint64(1)
	if baseline {
		deleteDelta = 0
		require.Empty(h.t, nativeBefore.Records)
	} else {
		require.Len(h.t, nativeBefore.Records, 1)
		for _, record := range nativeBefore.Records {
			require.Equal(h.t, outgoing.IP, record.Content)
		}
	}
	require.Equal(h.t, nativeBefore.Deletes+deleteDelta, after.Deletes)
	require.Equal(h.t, nativeBefore.WriteAttempts+1+deleteDelta, after.WriteAttempts, "the full primary/backup transition must make only its expected create/delete mutations")
	require.Len(h.t, actual, 1)
	require.Len(h.t, after.Records, 1)
	require.Equal(h.t, []string{selected.IP}, actual[0].Values, "only the selected member is published; the withdrawn member is absent")
	require.NotEqual(h.t, selected.IP, outgoing.IP)
	require.Equal(h.t, "FAKE_M405_ZONE", actual[0].ZoneID)
	require.Equal(h.t, h.fqdn, actual[0].Name)
	require.Equal(h.t, "A", actual[0].Type)
	require.Equal(h.t, "DEFAULT", actual[0].Line)
	require.True(h.t, actual[0].Enabled)
	require.True(h.t, strings.HasPrefix(actual[0].ID, "FAKE_M405_CREATED_"))
	for _, state := range states {
		if state.RecordKey == selected.RecordKey {
			var applied dnsprovider.Record
			require.NoError(h.t, json.Unmarshal(state.Applied, &applied))
			require.Equal(h.t, applied, actual[0])
			require.Equal(h.t, state.ProviderRecordID, actual[0].ID)
		} else {
			require.Empty(h.t, state.ProviderRecordID)
			require.True(h.t, len(state.Applied) == 0 || string(state.Applied) == "null")
		}
	}
	native, ok := after.Records[actual[0].ID]
	require.True(h.t, ok)
	require.Equal(h.t, actual[0].ID, native.ID)
	require.Equal(h.t, actual[0].ZoneID, native.ZoneID)
	require.Equal(h.t, actual[0].Name, native.Name)
	require.Equal(h.t, actual[0].Type, native.Type)
	require.Equal(h.t, selected.IP, native.Content)
	require.Equal(h.t, actual[0].TTL, native.TTL)
	require.False(h.t, native.Proxied)
	h.assertLineAvailability(paused)
	h.state.Evidence[name] = m405EffectEvidence{Log: log, DNSBefore: h.state.DNSInventoryBefore, DNSAfter: states, NativeBefore: nativeBefore, NativeAfter: after, Readback: actual, SelectedNodeID: selected.NodeID, SelectedIP: selected.IP, BaselineInventorySource: baselineSource, Source: "real Cloudflare adapter native GET + all selected/withdrawn member applied_json/readback generations + exact DNS task/outbox set + monitor DNS fences"}
	h.save()
	h.t.Logf("%s: VERIFIED switch log %d links all %d native tasks; selected %s node %s, withdrew node %s", name, log.ID, len(log.TaskIDs), selected.Role, selected.NodeID, outgoing.NodeID)
}

func (h *m405DNSEffectsHarness) wire(pointID uint64, method, path string, in, out proto.Message) {
	h.t.Helper()
	var raw []byte
	var err error
	if in != nil {
		raw, err = monitorproto.Encode(in)
		require.NoError(h.t, err)
		defer clear(raw)
	}
	nonce, err := monitorproto.NewNonce()
	require.NoError(h.t, err)
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature, err := monitorproto.Sign(monitorproto.Request{PointID: pointID, Method: method, Path: path, Timestamp: stamp, Nonce: nonce, Body: raw}, h.credentials[pointID])
	require.NoError(h.t, err)
	request, err := http.NewRequestWithContext(h.ctx, method, h.comm+path, bytes.NewReader(raw))
	require.NoError(h.t, err)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(monitorproto.HeaderPointID, strconv.FormatUint(pointID, 10))
	request.Header.Set(monitorproto.HeaderTimestamp, stamp)
	request.Header.Set(monitorproto.HeaderNonce, nonce)
	request.Header.Set(monitorproto.HeaderSignature, signature)
	response, err := h.client.Do(request)
	require.NoError(h.t, err)
	body, readErr := io.ReadAll(io.LimitReader(response.Body, monitorproto.MaxBodyBytes+1))
	closeErr := response.Body.Close()
	defer clear(body)
	require.NoError(h.t, readErr)
	require.NoError(h.t, closeErr)
	require.Equal(h.t, http.StatusOK, response.StatusCode, "controlled monitor %s %s must traverse the authenticated route", method, path)
	require.NoError(h.t, monitorproto.Decode(body, out))
}

// Returns true only after both original points submitted the same actual fresh
// assignment. No direct round/result/counter writes are made to PostgreSQL.
func (h *m405DNSEffectsHarness) controlledRound(success bool) bool {
	h.t.Helper()
	assigned := make([]map[uint64]*wire.Assignment, 2)
	for i, id := range h.state.PointIDs {
		h.wire(id, http.MethodPost, "/monitor/v1/heartbeat", &wire.HeartbeatRequest{MonitorVersion: "1.0.0-test-only", Capabilities: []string{"probe.http.v1", "probe.https.v1", "probe.tcp.v1", "probe.ping.v1"}}, new(wire.HeartbeatResponse))
		response := new(wire.TargetsResponse)
		h.wire(id, http.MethodGet, "/monitor/v1/targets", nil, response)
		assigned[i] = map[uint64]*wire.Assignment{}
		for _, assignment := range response.Assignments {
			if strconv.FormatUint(assignment.TargetId, 10) == h.state.TargetID && assignment.RoundId > h.state.InitialMaxRoundID && assignment.Deadline.AsTime().After(time.Now().Add(500*time.Millisecond)) {
				assigned[i][assignment.RoundId] = assignment
			}
		}
	}
	var ids []uint64
	for id := range assigned[0] {
		if assigned[1][id] != nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if len(ids) == 0 {
		return false
	}
	roundID := ids[0]
	a := assigned[0][roundID]
	require.True(h.t, proto.Equal(a, assigned[1][roundID]))
	require.NoError(h.t, monitorproto.ValidateAssignment(a))
	require.Equal(h.t, "HTTP", a.Protocol)
	index := slices.IndexFunc(h.state.Rounds, func(v m405ControlledEffectRound) bool { return v.RoundID == roundID })
	if index >= 0 && h.state.Rounds[index].Success != success {
		return false
	}
	if index < 0 {
		result := &wire.ProbeResult{TargetId: a.TargetId, RoundId: a.RoundId, TargetVersion: a.TargetVersion, PolicyVersion: a.PolicyVersion, AssignmentVersion: a.AssignmentVersion, Success: success, LatencyMs: 1, CheckedAt: timestamppb.Now()}
		if !success {
			result.ErrorCode = "HTTP_STATUS"
		}
		h.state.Rounds = append(h.state.Rounds, m405ControlledEffectRound{RoundID: roundID, Phase: h.state.Stage, Success: success, Result: result, Receipts: map[string]string{}})
		index = len(h.state.Rounds) - 1
		h.save()
	}
	accepted := true
	for _, id := range h.state.PointIDs {
		batch := &wire.ResultsRequest{Results: []*wire.ProbeResult{h.state.Rounds[index].Result}}
		response := new(wire.ResultsResponse)
		h.wire(id, http.MethodPost, "/monitor/v1/results", batch, response)
		digest, err := monitorproto.ResultDigest(batch)
		require.NoError(h.t, err)
		require.Equal(h.t, digest, response.Sha256)
		require.Len(h.t, response.Receipts, 1)
		receipt := response.Receipts[0]
		require.Equal(h.t, a.TargetId, receipt.TargetId)
		require.Equal(h.t, roundID, receipt.RoundId)
		require.Contains(h.t, []string{"ACCEPTED", "DUPLICATE", "LATE", "INVALIDATED"}, receipt.Status)
		accepted = accepted && (receipt.Status == "ACCEPTED" || receipt.Status == "DUPLICATE")
		h.state.Rounds[index].Receipts[strconv.FormatUint(id, 10)] = receipt.Status
		h.save()
	}
	return accepted
}
func (h *m405DNSEffectsHarness) drive(success bool, ready func() bool, afterRound func()) {
	h.t.Helper()
	deadline := time.Now().Add(85 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		if h.controlledRound(success) && afterRound != nil {
			afterRound()
		}
		if ready() {
			return
		}
		select {
		case <-h.ctx.Done():
			h.t.Fatal("controlled effects context expired")
		case <-time.After(250 * time.Millisecond):
		}
	}
	h.t.Fatal("controlled current results did not produce the required native/task readback within 85 seconds")
}
func (h *m405DNSEffectsHarness) bandwidthPaused() bool {
	h.t.Helper()
	var out struct{ Paused bool }
	h.admin(http.MethodGet, "/api/admin/v1/monitor-bandwidth/"+h.state.NodeID, nil, &out)
	return out.Paused
}
func (h *m405DNSEffectsHarness) sendTX(tx float64) {
	h.t.Helper()
	rx := 0.0
	raw, err := agentproto.Encode(&agentpb.HeartbeatRequest{AgentVersion: "1.0.0-test-only", OpenrestyVersion: "1.29.9.1", Capabilities: []string{"config-v1"}, SupportedSchemaVersions: []uint32{1}, Metrics: &agentpb.Metrics{SampledAt: timestamppb.Now(), BootId: "00000000-0000-4000-8000-000000000405", NetworkReceivedBps: &rx, NetworkSentBps: &tx, NetworkIntervalMs: 1000}})
	require.NoError(h.t, err)
	defer clear(raw)
	nonce, err := agentproto.NewNonce()
	require.NoError(h.t, err)
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature, err := agentproto.Sign(agentproto.Request{NodeID: h.agentID, Method: http.MethodPost, Path: "/agent/v1/heartbeat", Timestamp: stamp, Nonce: nonce, Body: raw}, h.agentKey)
	require.NoError(h.t, err)
	request, err := http.NewRequestWithContext(h.ctx, http.MethodPost, h.comm+"/agent/v1/heartbeat", bytes.NewReader(raw))
	require.NoError(h.t, err)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(agentproto.HeaderNodeID, h.state.NodeID)
	request.Header.Set(agentproto.HeaderTimestamp, stamp)
	request.Header.Set(agentproto.HeaderNonce, nonce)
	request.Header.Set(agentproto.HeaderSignature, signature)
	response, err := h.client.Do(request)
	require.NoError(h.t, err)
	_, readErr := io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	closeErr := response.Body.Close()
	require.NoError(h.t, readErr)
	require.NoError(h.t, closeErr)
	require.Equal(h.t, http.StatusOK, response.StatusCode)
}
func (h *m405DNSEffectsHarness) resultDigest() string {
	h.t.Helper()
	var raw string
	require.NoError(h.t, h.db.QueryRow(h.ctx, "SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY id)::text,'[]') FROM cdn_monitor_result r WHERE id=ANY($1::bigint[])", h.state.OriginalResultIDs).Scan(&raw))
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
func (h *m405DNSEffectsHarness) lineMembersDigest() string {
	h.t.Helper()
	var raw string
	require.NoError(h.t, h.db.QueryRow(h.ctx, "SELECT jsonb_agg(to_jsonb(m) ORDER BY id)::text FROM cdn_line_member m WHERE line_group_id=$1", h.lineGroupID).Scan(&raw))
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
func (h *m405DNSEffectsHarness) identityDigest() string {
	h.t.Helper()
	var raw string
	require.NoError(h.t, h.db.QueryRow(h.ctx, "SELECT jsonb_agg(jsonb_build_object('id',id,'installation_id',installation_id,'registration_request_id',registration_request_id,'credential_hash',credential_hash,'credential_ciphertext',credential_ciphertext) ORDER BY id)::text FROM cdn_monitor_point WHERE id=ANY($1::bigint[])", h.state.PointIDs).Scan(&raw))
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
func (h *m405DNSEffectsHarness) preserveHistory() {
	h.t.Helper()
	require.Equal(h.t, h.state.OriginalResultsSHA256, h.resultDigest(), "original committed PG result facts must stay byte-equivalent")
	require.Equal(h.t, h.state.IdentitiesSHA256, h.identityDigest(), "the original two identities and encrypted credentials must remain unchanged")
	require.Equal(h.t, h.state.OriginalSuccessSHA256, m405EffectFileDigest(h.t, filepath.Join(h.ui, "live-monitor-success.json")))
	require.Equal(h.t, h.state.OriginalStateSHA256, m405EffectFileDigest(h.t, filepath.Join(h.ui, "live-monitor-state.json")))
	require.Equal(h.t, h.state.LineMembersSHA256, h.lineMembersDigest(), "the original primary/backup membership rows must remain unchanged")
}
func m405EffectFileDigest(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	defer clear(raw)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// The readonly assertion uses the production provider adapter; only its native
// Cloudflare destination is redirected into this exact TEST ONLY fixture.
type m405EffectsNativeTransport struct{}

func (m405EffectsNativeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	// ListRecords first binds its explicit zone through FindZone. Permit only
	// that exact discovery query and the owned zone's record collection.
	zoneLookup := r.URL.Path == "/client/v4/zones" && r.URL.RawQuery == (url.Values{"name": {"example.test"}, "page": {"1"}, "per_page": {"50"}}).Encode()
	ownedRecords := r.URL.Path == "/client/v4/zones/FAKE_M405_ZONE/dns_records"
	if r.Method != http.MethodGet || r.URL.Scheme != "https" || r.URL.Host != "api.cloudflare.com" || r.URL.User != nil || r.URL.EscapedPath() != r.URL.Path || (!zoneLookup && !ownedRecords) {
		return nil, errors.New("unexpected supplemental native read target")
	}
	copy := r.Clone(r.Context())
	endpoint := *r.URL
	endpoint.Scheme, endpoint.Host = "http", "127.0.0.1:7836"
	copy.URL, copy.Host = &endpoint, endpoint.Host
	return http.DefaultTransport.RoundTrip(copy)
}
