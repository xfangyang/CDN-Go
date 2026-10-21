package data

import (
	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/installtoken"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"crypto/ed25519"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

type m302Fixture struct {
	agents  *NodeAgentRepo
	tasks   *NodeTaskRepo
	license *LicenseRuntimeRepo
	signer  ed25519.PrivateKey
	area    uint64
	now     time.Time
}

func m302Repository(t *testing.T, c *ent.Client, driver string) *m302Fixture {
	t.Helper()
	customers := m202Repository(t, c, driver)
	license, signer := m206Runtime(t, customers)
	m206Activate(t, license, signer)
	f := &m302Fixture{license: license, signer: signer, now: customers.Now()}
	clock := func() time.Time { return f.now }
	customers.Now = clock
	license.Now = clock
	inventory := NewNodeRepo(c, driver, license)
	inventory.Now = clock
	area, err := NewAreaRepo(inventory).Create(t.Context(), &pb.CreateAreaRequest{Data: &pb.Area{Name: proto.String("TEST ONLY M302 area")}})
	require.NoError(t, err)
	f.area = area.Id
	artifacts, err := testnodeartifacts.Create(t.TempDir())
	require.NoError(t, err)
	catalog, err := nodeartifacts.Load(artifacts.ConfigFile, artifacts.Public)
	require.NoError(t, err)
	f.agents = NewNodeAgentRepo(inventory, customers.secrets, catalog)
	f.tasks = &NodeTaskRepo{Agents: f.agents, System: NewSystemRepo(customers)}
	license.InstallWriteGuard()
	return f
}
func (f *m302Fixture) request(t *testing.T, tag string) *agentpb.RegisterRequest {
	t.Helper()
	repo := NewInstallTokenRepo(f.agents.Store)
	u := &biz.InstallTokenUsecase{Repository: repo, Catalog: f.agents.Catalog, License: f.license, TTL: 24 * time.Hour, Now: f.agents.Store.Now}
	issued, err := u.Issue(t.Context(), 1, &pb.IssueInstallTokenRequest{AreaId: f.area, ReleaseVersion: testnodeartifacts.Version})
	require.NoError(t, err)
	return &agentpb.RegisterRequest{InstallToken: issued.Token, InstallationId: uuid.NewString(), RegistrationRequestId: uuid.NewString(), Credential: []byte(strings.Repeat(tag, 32)), Hostname: "TEST-ONLY-M302-node", MainIp: "192.0.2.30", Ips: []string{"10.0.0.1", "127.0.0.1"}, Os: "linux", Arch: "amd64", AgentVersion: "0.0.0-test-only", OpenrestyVersion: "1.27.1.2", SupportedSchemaVersions: []uint32{1}}
}
func m302Heartbeat() *agentpb.HeartbeatRequest {
	return &agentpb.HeartbeatRequest{AgentVersion: "TEST ONLY Agent", OpenrestyVersion: "TEST ONLY OpenResty", SupportedSchemaVersions: []uint32{1}, Capabilities: []string{}, Metrics: &agentpb.Metrics{CpuPercent: 10, LoadOne: 1, MemoryTotalBytes: 100, MemoryUsedBytes: 50, DiskTotalBytes: 100, DiskUsedBytes: 50}}
}
func TestM302RegistrationRecoveryReadOnlyAndAddresses(t *testing.T) {
	runM302Registration(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM302Registration(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	f := m302Repository(t, c, driver)
	ctx := t.Context()
	request := f.request(t, "T")
	second := f.request(t, "S")
	id, err := f.agents.RegisterAgent(ctx, request)
	require.NoError(t, err)
	require.Positive(t, id)
	require.Equal(t, 1, c.Node.Query().CountX(ctx))
	require.Equal(t, 1, c.NodeAgent.Query().CountX(ctx))
	require.Zero(t, c.NodeIP.Query().CountX(ctx), "U-040 does not automatically attach discovered interfaces")
	row, err := c.Node.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "192.0.2.30", row.MainIP)
	require.Equal(t, node.StatusPENDING_INIT, row.Status)
	require.Nil(t, row.Type)
	agent, err := c.NodeAgent.Query().Where(nodeagent.NodeIDEQ(id)).Only(ctx)
	require.NoError(t, err)
	require.True(t, agent.CredentialHash == agentproto.CredentialHash(request.Credential))
	require.True(t, strings.HasPrefix(agent.CredentialCiphertext, "enc:v1:"))
	require.Equal(t, request.Ips, agent.ReportedIps)
	read, err := f.agents.Credential(ctx, id)
	require.NoError(t, err)
	require.True(t, string(read) == string(request.Credential))
	clear(read)
	originalIP := request.MainIp
	request.MainIp = "10.1.2.3"
	request.Ips = []string{"10.2.3.4"}
	again, err := f.agents.RegisterAgent(ctx, request)
	require.NoError(t, err)
	require.Equal(t, id, again)
	row, err = c.Node.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, originalIP, row.MainIP)
	require.Zero(t, c.NodeIP.Query().CountX(ctx))
	for _, alter := range []func(*agentpb.RegisterRequest){func(r *agentpb.RegisterRequest) { r.InstallationId = uuid.NewString() }, func(r *agentpb.RegisterRequest) { r.RegistrationRequestId = uuid.NewString() }, func(r *agentpb.RegisterRequest) { r.Credential = []byte(strings.Repeat("X", 32)) }} {
		changed := proto.Clone(request).(*agentpb.RegisterRequest)
		alter(changed)
		_, err = f.agents.RegisterAgent(ctx, changed)
		require.Error(t, err)
	}
	require.NoError(t, c.LicenseRuntime.UpdateOneID(1).SetBlockedReason("SUSPENDED").Exec(ctx))
	_, err = f.agents.RegisterAgent(ctx, second)
	require.True(t, biz.IsLicenseReadOnly(err))
	require.Equal(t, 1, c.Node.Query().CountX(ctx))
	require.Equal(t, 1, c.InstallToken.Query().Where(installtoken.ConsumedAtNotNil()).CountX(ctx))
	again, err = f.agents.RegisterAgent(ctx, request)
	require.NoError(t, err, "precise retry reads the existing registration without creating a new node")
	require.Equal(t, id, again)
	hb := m302Heartbeat()
	require.NoError(t, f.agents.HeartbeatAgent(ctx, id, hb))
	view, err := f.agents.Store.Get(ctx, id)
	require.NoError(t, err)
	require.True(t, view.Online)
	f.now = f.now.Add(60 * time.Second)
	view, err = f.agents.Store.Get(ctx, id)
	require.NoError(t, err)
	require.True(t, view.Online)
	f.now = f.now.Add(time.Nanosecond)
	view, err = f.agents.Store.Get(ctx, id)
	require.NoError(t, err)
	require.False(t, view.Online)
	require.Error(t, c.NodeAgent.UpdateOneID(agent.ID).SetCredentialCiphertext("TEST ONLY invalid").Exec(biz.WithAgentIngest(ctx)), "ingest cannot edit identities or credentials")
	m206Activate(t, f.license, f.signer)
	require.NoError(t, c.NodeAgent.UpdateOneID(agent.ID).SetCredentialRevokedAt(f.now).Exec(ctx))
	_, err = f.agents.Credential(ctx, id)
	require.Error(t, err)
	require.Error(t, f.agents.HeartbeatAgent(ctx, id, hb))
	_, err = f.agents.RegisterAgent(ctx, request)
	require.Error(t, err)
}
func TestM302RegistrationRollbackAndExpiry(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m302Repository(t, c, "sqlite3")
	ctx := t.Context()
	request := f.request(t, "R")
	fail := true
	c.InstallToken.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail && m.Op().Is(ent.OpUpdateOne) {
				return nil, errors.New("TEST ONLY final token write failure")
			}
			return next.Mutate(ctx, m)
		})
	})
	_, err := f.agents.RegisterAgent(ctx, request)
	require.Error(t, err)
	require.Zero(t, c.Node.Query().CountX(ctx))
	require.Zero(t, c.NodeAgent.Query().CountX(ctx))
	require.Zero(t, c.InstallToken.Query().Where(installtoken.ConsumedAtNotNil()).CountX(ctx))
	fail = false
	token, err := c.InstallToken.Query().Where(installtoken.TokenHashEQ(biz.InstallTokenHash(request.InstallToken))).Only(ctx)
	require.NoError(t, err)
	f.now = token.ExpiresAt
	_, err = f.agents.RegisterAgent(ctx, request)
	require.Error(t, err)
	require.Zero(t, c.Node.Query().CountX(ctx))
}
func TestM302NodeTaskOwnershipLeasesAndPersistentResults(t *testing.T) {
	runM302Tasks(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM302Tasks(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	f := m302Repository(t, c, driver)
	ctx := t.Context()
	first := f.request(t, "A")
	second := f.request(t, "B")
	id, err := f.agents.RegisterAgent(ctx, first)
	require.NoError(t, err)
	other, err := f.agents.RegisterAgent(ctx, second)
	require.NoError(t, err)
	_, err = f.tasks.Queue(ctx, id, "TEST ONLY pending node", "PURGE_URL", []byte(`{"TEST ONLY":"payload"}`), biz.TaskOptions{})
	require.Error(t, err)
	require.NoError(t, c.Node.UpdateOneID(id).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Exec(ctx))
	require.NoError(t, c.Node.UpdateOneID(other).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Exec(ctx))
	payload := []byte(`{"TEST ONLY":"sensitive payload"}`)
	taskID, err := f.tasks.Queue(ctx, id, "TEST-ONLY-M302-TASK", "PURGE_URL", payload, biz.TaskOptions{})
	require.NoError(t, err)
	again, err := f.tasks.Queue(ctx, id, "TEST-ONLY-M302-TASK", "PURGE_URL", payload, biz.TaskOptions{})
	require.NoError(t, err)
	require.Equal(t, taskID, again)
	_, err = f.tasks.Queue(ctx, other, "TEST-ONLY-M302-TASK", "PURGE_URL", payload, biz.TaskOptions{})
	require.Error(t, err)
	local, err := f.tasks.System.ClaimTask(ctx, f.now, nil)
	require.NoError(t, err)
	require.Nil(t, local, "master worker cannot steal an Agent task")
	empty, err := f.tasks.ClaimNodeTask(ctx, other)
	require.NoError(t, err)
	require.Nil(t, empty)
	claim, err := f.tasks.ClaimNodeTask(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, claim)
	require.Equal(t, taskID, claim.Id)
	require.True(t, string(claim.Payload) == string(payload))
	stale := &agentpb.TaskResultRequest{Id: taskID, LeaseRevision: claim.LeaseRevision, Success: true, Result: []byte("TEST ONLY successful result")}
	require.Error(t, f.tasks.CompleteNodeTask(ctx, other, stale))
	f.now = f.now.Add(biz.TaskLease)
	require.Error(t, f.tasks.CompleteNodeTask(ctx, id, stale), "exact lease deadline is expired")
	newer, err := f.tasks.ClaimNodeTask(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, newer)
	require.Greater(t, newer.LeaseRevision, claim.LeaseRevision)
	require.Error(t, f.tasks.CompleteNodeTask(ctx, id, stale))
	result := proto.Clone(stale).(*agentpb.TaskResultRequest)
	result.LeaseRevision = newer.LeaseRevision
	require.NoError(t, f.tasks.CompleteNodeTask(ctx, id, result))
	require.NoError(t, f.tasks.CompleteNodeTask(ctx, id, result), "lost result acknowledgement can be retried exactly")
	result.Result = []byte("TEST ONLY changed result")
	require.Error(t, f.tasks.CompleteNodeTask(ctx, id, result))
	require.Equal(t, outbox.StatusSUCCEEDED, c.Outbox.GetX(ctx, taskID).Status)
	persisted := c.NodeTask.GetX(ctx, taskID)
	require.True(t, strings.HasPrefix(persisted.ResultCiphertext, "enc:v1:"))
	require.False(t, strings.Contains(persisted.ResultCiphertext, "successful result"))
	plain, err := f.agents.Secrets.Open(nodeTaskResultAAD(id, taskID), persisted.ResultCiphertext)
	require.NoError(t, err)
	defer clear(plain)
	var decoded agentpb.TaskResultRequest
	require.NoError(t, agentproto.Decode(plain, &decoded))
	require.Equal(t, newer.LeaseRevision, decoded.LeaseRevision)
	taskID, err = f.tasks.Queue(ctx, id, "TEST-ONLY-M302-UNSUPPORTED", "UPGRADE_EDGE", []byte(`{}`), biz.TaskOptions{})
	require.NoError(t, err)
	claim, err = f.tasks.ClaimNodeTask(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, claim)
	unsupported := &agentpb.TaskResultRequest{Id: taskID, LeaseRevision: claim.LeaseRevision, ErrorCode: "UNSUPPORTED_TASK"}
	require.NoError(t, f.tasks.CompleteNodeTask(ctx, id, unsupported))
	require.NoError(t, f.tasks.CompleteNodeTask(ctx, id, unsupported))
	require.Equal(t, outbox.StatusFAILED, c.Outbox.GetX(ctx, taskID).Status)
	taskID, err = f.tasks.Queue(ctx, id, "TEST-ONLY-M302-READONLY", "PURGE_DIR", []byte(`{}`), biz.TaskOptions{})
	require.NoError(t, err)
	require.NoError(t, c.LicenseRuntime.UpdateOneID(1).SetBlockedReason("SUSPENDED").Exec(ctx))
	claim, err = f.tasks.ClaimNodeTask(ctx, id)
	require.NoError(t, err)
	require.Nil(t, claim)
	require.Zero(t, c.Outbox.GetX(ctx, taskID).Attempts)
	require.Equal(t, outbox.StatusPENDING, c.Outbox.GetX(ctx, taskID).Status)
	require.NoError(t, f.agents.HeartbeatAgent(ctx, id, m302Heartbeat()))
}
func runM302ConcurrentRegistration(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	f := m302Repository(t, c, driver)
	ctx := t.Context()
	prior := f.request(t, "P")
	_, err := f.agents.RegisterAgent(ctx, prior)
	require.NoError(t, err)
	requests := []*agentpb.RegisterRequest{f.request(t, "D"), f.request(t, "E")}
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, request := range requests {
		wg.Go(func() { _, e := f.agents.RegisterAgent(ctx, request); errs <- e })
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 2, c.Node.Query().CountX(ctx))
	require.Equal(t, 2, c.NodeAgent.Query().CountX(ctx))
	require.Equal(t, 2, c.InstallToken.Query().Where(installtoken.ConsumedAtNotNil()).CountX(ctx))
}
