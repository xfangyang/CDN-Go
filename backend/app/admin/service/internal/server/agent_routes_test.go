package server

import (
	"bytes"
	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/app/admin/service/internal/service"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/agentproto"
	appcrypto "cdn-go/pkg/crypto"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	crud "github.com/tx7do/go-crud/entgo"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/proto"
)

type machineFixture struct {
	service       *service.AgentService
	agents        *data.NodeAgentRepo
	tasks         *data.NodeTaskRepo
	token         string
	area          uint64
	request       *agentpb.RegisterRequest
	cache         *redis.Client
	licensePublic ed25519.PublicKey
	catalogPublic ed25519.PublicKey
}

func newMachineFixture(t *testing.T, client *crud.EntClient[*ent.Client], driver string, cache *redis.Client, artifactDirectories ...string) *machineFixture {
	t.Helper()
	ctx := t.Context()
	bctx := bootstrap.NewContextWithParam(ctx, nil, &conf.Bootstrap{Data: &conf.Data{Database: &conf.Data_Database{Driver: driver}}}, bLogger.NopLogger())
	keys, err := appcrypto.NewKeyring("test-only", map[string][]byte{"test-only": bytes.Repeat([]byte{0x54}, 32)})
	require.NoError(t, err)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	license := data.NewLicenseRuntimeRepo(client.Client(), keys, public, func() (string, error) { return strings.Repeat("a", 64), nil }, driver, "https://test-only.invalid")
	require.NoError(t, license.Initialize(ctx))
	attempt, err := license.Begin(ctx)
	require.NoError(t, err)
	defer clear(attempt.Credential)
	now := time.Now().UTC().Truncate(time.Second)
	machine, err := licenseproto.HashMachineCode(strings.Repeat("a", 64))
	require.NoError(t, err)
	grant := licenseproto.Grant{Schema: "v1", LicenseID: 1, CustomerName: "TEST ONLY M302", DeploymentID: attempt.Deployment, BoundIP: "192.0.2.1", MachineCodeHash: machine, NodeLimit: 4, Features: []string{}, ValidFrom: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), GraceDays: 7, OfflineLeaseUntil: now.Add(72 * time.Hour).Format(time.RFC3339), IssuedAt: now.Format(time.RFC3339), BindingGeneration: 1}
	signed, err := licenseproto.SignGrant(grant, private)
	require.NoError(t, err)
	require.NoError(t, license.Accept(ctx, attempt, "activate", signed, nil))
	customers := data.NewCustomerRepo(bctx, client, nil, keys)
	customers.License = license
	system := data.NewSystemRepo(customers)
	inventory := data.NewNodeRepo(client.Client(), driver, license)
	a, err := data.NewAreaRepo(inventory).Create(ctx, &pb.CreateAreaRequest{Data: &pb.Area{Name: proto.String("TEST ONLY M302 HTTP area")}})
	require.NoError(t, err)
	artifactDirectory := t.TempDir()
	if len(artifactDirectories) > 0 {
		require.Len(t, artifactDirectories, 1)
		artifactDirectory = artifactDirectories[0]
	}
	artifacts, err := testnodeartifacts.Create(artifactDirectory)
	require.NoError(t, err)
	catalog, err := nodeartifacts.Load(artifacts.ConfigFile, artifacts.Public)
	require.NoError(t, err)
	tokens := data.NewInstallTokenRepo(inventory)
	issued, err := (&biz.InstallTokenUsecase{Repository: tokens, Catalog: catalog, License: license, TTL: time.Hour, Now: inventory.Now}).Issue(ctx, 1, &pb.IssueInstallTokenRequest{AreaId: a.Id, ReleaseVersion: testnodeartifacts.Version})
	require.NoError(t, err)
	agents := data.NewNodeAgentRepo(inventory, keys, catalog)
	wake := &data.AgentWakeup{Client: cache}
	tasks := &data.NodeTaskRepo{Agents: agents, System: system, Wakeup: wake}
	configPublic, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	f := &machineFixture{agents: agents, tasks: tasks, token: issued.Token, area: a.Id, cache: cache, request: &agentpb.RegisterRequest{InstallToken: issued.Token, InstallationId: uuid.NewString(), RegistrationRequestId: uuid.NewString(), Credential: []byte(strings.Repeat("T", 32)), Hostname: "TEST-ONLY-M302-HTTP", MainIp: "192.0.2.31", Ips: []string{"10.1.2.3"}, Os: "linux", Arch: "amd64", AgentVersion: "TEST ONLY", OpenrestyVersion: "1.27.1.2", SupportedSchemaVersions: []uint32{1}}}
	f.licensePublic = public
	f.catalogPublic = artifacts.Public
	f.service = &service.AgentService{Registration: &biz.AgentRegistration{Repository: agents, ConfigSigningPublicKey: configPublic, Now: inventory.Now}, Heartbeats: &biz.AgentHeartbeat{Repository: agents, Now: inventory.Now}, Tasks: &biz.NodeTasks{Repository: tasks, Wakeup: wake, Now: inventory.Now}, Runtime: agents, Artifacts: agents, InstallationBindings: agents, Nonces: &data.AgentNonceCache{Client: cache}, Now: inventory.Now}
	license.InstallWriteGuard()
	return f
}
func machineRequest(t *testing.T, h http.Handler, f *machineFixture, method, path string, body []byte, id uint64) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "https://machine.test"+path, bytes.NewReader(body))
	r.TLS = &tls.ConnectionState{}
	if id != 0 {
		nonce, err := agentproto.NewNonce()
		require.NoError(t, err)
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		signature, err := agentproto.Sign(agentproto.Request{Method: method, Path: r.URL.EscapedPath(), NodeID: id, Timestamp: stamp, Nonce: nonce, Body: body}, f.request.Credential)
		require.NoError(t, err)
		r.Header.Set(agentproto.HeaderNodeID, strconv.FormatUint(id, 10))
		r.Header.Set(agentproto.HeaderTimestamp, stamp)
		r.Header.Set(agentproto.HeaderNonce, nonce)
		r.Header.Set(agentproto.HeaderSignature, signature)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestM302MachineHTTPAuthenticationAndRestrictedArtifacts(t *testing.T) {
	cacheServer := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: cacheServer.Addr(), MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	client := enttest.NewEntClientForTest(t)
	f := newMachineFixture(t, client, "sqlite3", cache)
	h, routes, err := communicationRoutes(f.service, false)
	require.NoError(t, err)
	require.Len(t, routes, 13)
	raw, err := agentproto.Encode(f.request)
	require.NoError(t, err)
	response := machineRequest(t, h, f, "POST", "/agent/v1/register", raw, 0)
	require.Equal(t, 200, response.Code)
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	registered := new(agentpb.RegisterResponse)
	require.NoError(t, agentproto.Decode(response.Body.Bytes(), registered))
	require.Positive(t, registered.NodeId)
	repeated := machineRequest(t, h, f, "POST", "/agent/v1/register", raw, 0)
	require.Equal(t, 200, repeated.Code)
	require.Equal(t, 1, client.Client().Node.Query().CountX(t.Context()))
	hb, err := agentproto.Encode(&agentpb.HeartbeatRequest{SupportedSchemaVersions: []uint32{1}, Metrics: &agentpb.Metrics{CpuPercent: 10}, AgentVersion: "TEST ONLY", OpenrestyVersion: "1.27.1.2"})
	require.NoError(t, err)
	response = machineRequest(t, h, f, "POST", "/agent/v1/heartbeat", hb, registered.NodeId)
	require.Equal(t, 200, response.Code)
	require.NotNil(t, client.Client().NodeAgent.Query().Where(nodeagent.NodeIDEQ(registered.NodeId)).OnlyX(t.Context()).LastHeartbeatAt)
	response = machineRequest(t, h, f, "GET", "/agent/v1/tasks?wait=0&node_id=999", nil, registered.NodeId)
	require.Equal(t, 400, response.Code)
	response = machineRequest(t, h, f, "GET", "/agent/v1/tasks?wait=0&known_version=0", nil, registered.NodeId)
	require.Equal(t, 200, response.Code)
	for _, path := range []string{"/api/admin/v1/nodes", "/monitor/v1/heartbeat", "/debug/pprof/"} {
		response = machineRequest(t, h, f, "GET", path, nil, 0)
		require.Equal(t, 404, response.Code)
	}
	// M3-03: newly delivered configuration routes require machine authentication; unrelated routes stay 404.
	response = machineRequest(t, h, f, "GET", "/agent/v1/configs/1", nil, 0)
	require.Equal(t, 401, response.Code)
	req := httptest.NewRequest("POST", "https://machine.test/agent/v1/heartbeat", bytes.NewReader(hb))
	req.Header.Set("Authorization", "Bearer TEST-ONLY-PORTAL-JWT")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, 401, w.Code)
	filePath := "/agent/v1/artifacts/test-only-agent.txt"
	response = machineRequest(t, h, f, "GET", filePath, nil, registered.NodeId)
	require.Equal(t, 200, response.Code)
	require.NotEmpty(t, response.Header().Get("X-Release-Manifest"))
	req = httptest.NewRequest("GET", "https://machine.test"+filePath, nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, 401, w.Code, "consumption ends installation-token downloads")
	response = machineRequest(t, h, f, "GET", "/agent/v1/artifacts/credential", nil, registered.NodeId)
	require.Equal(t, 404, response.Code)
	cacheServer.Close()
	response = machineRequest(t, h, f, "POST", "/agent/v1/heartbeat", hb, registered.NodeId)
	require.Equal(t, 503, response.Code, "nonce cache failures close machine authentication")
}
func TestM302UnconsumedDownloadRangeDoesNotConsumeToken(t *testing.T) {
	cacheServer := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: cacheServer.Addr()})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	client := enttest.NewEntClientForTest(t)
	f := newMachineFixture(t, client, "sqlite3", cache)
	h, _, err := communicationRoutes(f.service, false)
	require.NoError(t, err)
	request := httptest.NewRequest("GET", "https://machine.test/agent/v1/artifacts/test-only-agent.txt", nil)
	request.Header.Set("Authorization", "Bearer "+f.token)
	request.Header.Set("Range", "bytes=2-5")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	require.Equal(t, 206, response.Code)
	require.Len(t, response.Body.Bytes(), 4)
	require.Equal(t, 0, client.Client().Node.Query().CountX(t.Context()))
	token := client.Client().InstallToken.Query().OnlyX(t.Context())
	require.Nil(t, token.ConsumedAt)
	require.Nil(t, token.ConsumedNodeID)
	raw, err := base64.RawURLEncoding.DecodeString(response.Header().Get("X-Release-Manifest"))
	require.NoError(t, err)
	require.NotEmpty(t, raw)
	bad := httptest.NewRequest("GET", "http://machine.test/agent/v1/artifacts/test-only-agent.txt", nil)
	bad.TLS = nil
	bad.Header.Set("Authorization", "Bearer "+f.token)
	response = httptest.NewRecorder()
	h.ServeHTTP(response, bad)
	require.Equal(t, 400, response.Code)
}

// M3-07 / R-NODE-02: ES delivery uses the authenticated node identity, never a body ID.
type m307CredentialReader struct{ node uint64 }

func (r *m307CredentialReader) Credential(_ context.Context, id uint64) (*agentpb.ESCredentialResponse, error) {
	r.node = id
	return &agentpb.ESCredentialResponse{Url: "https://es.test-only.invalid:9200", CaPem: []byte("TEST ONLY public CA"), KeyId: "TEST_ONLY_KEY_ID", ApiKey: "TEST_ONLY_API_KEY", Generation: 2}, nil
}
func TestM307ESCredentialMachineBoundary(t *testing.T) {
	cacheServer := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: cacheServer.Addr(), MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	client := enttest.NewEntClientForTest(t)
	f := newMachineFixture(t, client, "sqlite3", cache)
	id, err := f.agents.RegisterAgent(t.Context(), f.request)
	require.NoError(t, err)
	keys := new(m307CredentialReader)
	f.service.ESKeys = keys
	h, _, err := communicationRoutes(f.service, false)
	require.NoError(t, err)
	response := machineRequest(t, h, f, "POST", "/agent/v1/es-credential", []byte("{}"), id)
	require.Equal(t, 200, response.Code)
	require.Equal(t, id, keys.node)
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	payload := new(agentpb.ESCredentialResponse)
	require.NoError(t, agentproto.Decode(response.Body.Bytes(), payload))
	require.Equal(t, uint64(2), payload.Generation)
	response = machineRequest(t, h, f, "POST", "/agent/v1/es-credential", []byte(`{"nodeId":"999"}`), id)
	require.Equal(t, 400, response.Code)
	response = machineRequest(t, h, f, "POST", "/agent/v1/es-credential", []byte("{}"), id+1)
	require.Equal(t, 401, response.Code)
	response = machineRequest(t, h, f, "POST", "/agent/v1/es-credential", []byte("{}"), 0)
	require.Equal(t, 401, response.Code)
}

// M3-10: the bootstrap is an explicit TLS communication route, independent of
// portal fallback; metadata remains token/HMAC protected and consumable once.
func TestM310InstallerAndMetadataHTTP(t *testing.T) {
	cacheServer := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: cacheServer.Addr(), MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	client := enttest.NewEntClientForTest(t)
	f := newMachineFixture(t, client, "sqlite3", cache)
	h, _, e := communicationRoutes(f.service, false)
	require.NoError(t, e)
	response := machineRequest(t, h, f, "GET", "/agent/install.sh", nil, 0)
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), "NODE_REPAIR_REJECTS_NEW_PARAMETERS")
	insecure := httptest.NewRecorder()
	h.ServeHTTP(insecure, httptest.NewRequest("GET", "http://test.invalid/agent/install.sh", nil))
	require.Equal(t, 400, insecure.Code)
	req := httptest.NewRequest("GET", "https://machine.test/agent/v1/installation", nil)
	req.TLS = &tls.ConnectionState{}
	req.Header.Set("Authorization", "Bearer "+f.token)
	response = httptest.NewRecorder()
	h.ServeHTTP(response, req)
	require.Equal(t, 200, response.Code)
	require.NotContains(t, response.Body.String(), f.token)
	raw, e := agentproto.Encode(f.request)
	require.NoError(t, e)
	response = machineRequest(t, h, f, "POST", "/agent/v1/register", raw, 0)
	require.Equal(t, 200, response.Code)
	var registered agentpb.RegisterResponse
	require.NoError(t, agentproto.Decode(response.Body.Bytes(), &registered))
	response = httptest.NewRecorder()
	h.ServeHTTP(response, req.Clone(t.Context()))
	require.Equal(t, 401, response.Code)
	response = machineRequest(t, h, f, "GET", "/agent/v1/installation", nil, registered.NodeId)
	require.Equal(t, 200, response.Code)
	response = machineRequest(t, h, f, "GET", "/agent/v1/installation", nil, 0)
	require.Equal(t, 401, response.Code)
}
