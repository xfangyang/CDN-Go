package data

import (
	api "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/upgradetarget"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/nodeartifacts"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type m308Fixture struct {
	f   *m302Fixture
	r   *NodeUpgradeRepo
	c   *ent.Client
	ids []uint64
}

func m308Repository(t *testing.T, c *ent.Client, driver string, n int) *m308Fixture {
	t.Helper()
	f := m302Repository(t, c, driver)
	fixture, e := testnodeartifacts.Create(t.TempDir())
	require.NoError(t, e)
	directory := filepath.Join(filepath.Dir(fixture.Directory), "1.10.0")
	require.NoError(t, os.Rename(fixture.Directory, directory))
	fixture.Directory = directory
	fixture.Manifest.Version = "1.10.0"
	fixture.Manifest.MinimumUpgradeVersion = "1.9.0"
	require.NoError(t, fixture.SaveManifest())
	raw, e := os.ReadFile(fixture.ConfigFile)
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(fixture.ConfigFile, []byte(strings.ReplaceAll(string(raw), testnodeartifacts.Version, "1.10.0")), 0600))
	catalog, e := nodeartifacts.Load(fixture.ConfigFile, fixture.Public)
	require.NoError(t, e)
	u := &m308Fixture{f: f, r: NewNodeUpgradeRepo(f.agents.Store, f.tasks.System, catalog), c: c}
	for i := 0; i < n; i++ {
		node, e := c.Node.Create().SetAreaID(f.area).SetMainIP(fmt.Sprintf("192.0.2.%d", 1+i%250)).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Save(t.Context())
		require.NoError(t, e)
		credential := []byte(strings.Repeat("T", 32))
		sealed, e := f.tasks.System.secrets.Seal(biz.NodeAgentCredentialAAD(node.ID), credential)
		require.NoError(t, e)
		_, e = c.NodeAgent.Create().SetNodeID(node.ID).SetInstallationID(uuid.NewString()).SetRegistrationRequestID(uuid.NewString()).SetCredentialHash(agentproto.CredentialHash(credential)).SetCredentialCiphertext(sealed).SetAgentVersion("1.9.0").SetLastHeartbeatAt(f.now).SetOs("linux").SetArch("amd64").Save(t.Context())
		require.NoError(t, e)
		u.ids = append(u.ids, node.ID)
	}
	return u
}
func (f *m308Fixture) create(t *testing.T) *pb.NodeUpgrade {
	t.Helper()
	p, e := f.r.Create(t.Context(), &pb.CreateNodeUpgradeRequest{RequestId: uuid.NewString(), Version: "1.10.0", NodeIds: f.ids})
	require.NoError(t, e)
	return p
}
func (f *m308Fixture) tick(t *testing.T) error {
	t.Helper()
	f.f.now = f.f.now.Add(time.Second)
	j, e := f.f.tasks.System.ClaimTask(t.Context(), f.f.now, []string{biz.NodeUpgradeTask})
	require.NoError(t, e)
	require.NotNil(t, j)
	e = f.r.Execute(t.Context(), j)
	reason := ""
	var stop *biz.TaskCancellation
	if errors.As(e, &stop) {
		reason = stop.Reason
	}
	require.NoError(t, f.f.tasks.System.FinishTask(t.Context(), j, f.f.now, e, reason))
	return e
}
func (f *m308Fixture) healthy(t *testing.T, id uint64) *api.UpgradeStatusRequest {
	t.Helper()
	task, e := f.f.tasks.ClaimNodeTask(t.Context(), id)
	require.NoError(t, e)
	require.NotNil(t, task)
	var p struct {
		TargetID uint64 `json:"target_id"`
	}
	require.NoError(t, json.Unmarshal(task.Payload, &p))
	q := &api.UpgradeStatusRequest{TargetId: p.TargetID, TaskId: task.Id, LeaseRevision: task.LeaseRevision, Stage: "STARTED", Version: "1.9.0"}
	resp, e := f.r.Report(t.Context(), id, q)
	require.NoError(t, e)
	require.Equal(t, "WAIT", resp.Action)
	require.NoError(t, f.c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(id)).SetAgentVersion("1.10.0").SetLastHeartbeatAt(f.f.now).Exec(t.Context()))
	q.Stage = "HEALTHY"
	q.Version = "1.10.0"
	q.LocalHealthy = true
	before := f.c.ChangeOutbox.Query().CountX(t.Context())
	resp, e = f.r.Report(t.Context(), id, q)
	require.NoError(t, e)
	require.Equal(t, "WAIT", resp.Action, "health confirmation alone cannot finish the rolling plan")
	// R-NODE-07: the upgraded node gets its configuration again, once, so the new edge scripts run.
	require.Equal(t, before+1, f.c.ChangeOutbox.Query().CountX(t.Context()))
	_, e = f.r.Report(t.Context(), id, q)
	require.NoError(t, e)
	require.Equal(t, before+1, f.c.ChangeOutbox.Query().CountX(t.Context()))
	return q
}

// R-NODE-07 / U-046: observation starts at confirmed health, and heartbeats/lease delivery alone are insufficient.
func TestM308DurableCanaryBoundariesAndFailure(t *testing.T) {
	runM308Canary(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM308Canary(t *testing.T, c *ent.Client, driver string) *m308Fixture {
	f := m308Repository(t, c, driver, 6)
	p := f.create(t)
	require.ErrorAs(t, f.tick(t), new(*biz.TaskDeferred))
	require.Equal(t, 1, c.UpgradeTarget.Query().Where(upgradetarget.StatusEQ("QUEUED")).CountX(t.Context()))
	q := f.healthy(t, f.ids[0])
	require.ErrorAs(t, f.tick(t), new(*biz.TaskDeferred))
	// Renew the real NodeTask lease and all heartbeats while moving a virtual clock to the exact observation boundary.
	for range 59 {
		f.f.now = f.f.now.Add(5 * time.Second)
		require.NoError(t, c.NodeAgent.Update().SetLastHeartbeatAt(f.f.now).Exec(t.Context()))
		_, e := f.r.Report(t.Context(), f.ids[0], q)
		require.NoError(t, e)
	}
	require.ErrorAs(t, f.tick(t), new(*biz.TaskDeferred))
	require.Equal(t, 0, c.UpgradeTarget.Query().Where(upgradetarget.BatchNumberGT(0), upgradetarget.StatusEQ("QUEUED")).CountX(t.Context()))
	f.f.now = f.f.now.Add(4 * time.Second)
	require.ErrorAs(t, f.tick(t), new(*biz.TaskDeferred))
	require.Equal(t, 2, c.UpgradeTarget.Query().Where(upgradetarget.StatusEQ("QUEUED")).CountX(t.Context()))
	// A failure in the first subsequent batch freezes the remaining original targets.
	task, e := f.f.tasks.ClaimNodeTask(t.Context(), f.ids[1])
	require.NoError(t, e)
	var payload struct {
		TargetID uint64 `json:"target_id"`
	}
	require.NoError(t, json.Unmarshal(task.Payload, &payload))
	bad := &api.UpgradeStatusRequest{TargetId: payload.TargetID, TaskId: task.Id, LeaseRevision: task.LeaseRevision, Stage: "STARTED", Version: "1.9.0"}
	_, e = f.r.Report(t.Context(), f.ids[1], bad)
	require.NoError(t, e)
	bad.Stage = "FAILED"
	response, e := f.r.Report(t.Context(), f.ids[1], bad)
	require.NoError(t, e)
	require.Equal(t, "ROLLBACK", response.Action)
	require.ErrorAs(t, f.tick(t), new(*biz.UpgradeFailed))
	require.Equal(t, 0, c.UpgradeTarget.Query().Where(upgradetarget.BatchNumberGT(1), upgradetarget.StatusEQ("QUEUED")).CountX(t.Context()))
	bad.Stage = "ROLLED_BACK"
	// The task was handed out again meanwhile (the master restarted): rolling back still ends it.
	require.NoError(t, c.Outbox.UpdateOneID(bad.TaskId).AddRevision(1).Exec(t.Context()))
	response, e = f.r.Report(t.Context(), f.ids[1], bad)
	require.NoError(t, e)
	require.Equal(t, "COMPLETE", response.Action)
	require.True(t, biz.TaskTerminal(string(c.Outbox.GetX(t.Context(), bad.TaskId).Status)))
	// R-NODE-07: an attempt that shows up again after the target is settled is told to stop.
	require.NoError(t, c.Outbox.UpdateOneID(bad.TaskId).SetStatus("PENDING").Exec(t.Context()))
	again := &api.UpgradeStatusRequest{TargetId: bad.TargetId, TaskId: bad.TaskId, LeaseRevision: bad.LeaseRevision + 1, Stage: "STARTED", Version: "1.9.0"}
	response, e = f.r.Report(t.Context(), f.ids[1], again)
	require.NoError(t, e)
	require.Equal(t, "CANCEL", response.Action)
	require.True(t, biz.TaskTerminal(string(c.Outbox.GetX(t.Context(), bad.TaskId).Status)))
	before, e := f.r.Get(t.Context(), p.Id)
	require.NoError(t, e)
	require.Equal(t, "ROLLED_BACK", before.Targets[1].Status)
	require.Equal(t, "1.9.0", before.Targets[1].RollbackVersion)
	// Existing healthy targets retain completed effects; no rollback is requested for them.
	response, e = f.r.Report(t.Context(), f.ids[0], q)
	require.NoError(t, e)
	require.Equal(t, "COMPLETE", response.Action)
	_, e = f.r.Report(t.Context(), f.ids[2], q)
	require.Error(t, e, "another node cannot report or renew the canary")
	require.NoError(t, f.r.Reconcile(t.Context()))
	return f
}

// R-NODE-07: exercise the complete durable batching algorithm at small and capped totals.
func TestM308OriginalTargetBatchSizesAndRestart(t *testing.T) {
	for _, n := range []int{1, 2, 5, 6, 100, 101} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			c := enttest.NewEntClientForTest(t).Client()
			f := m308Repository(t, c, "sqlite3", n)
			p := f.create(t)
			require.ErrorAs(t, f.tick(t), new(*biz.TaskDeferred))
			first := f.healthy(t, f.ids[0])
			for range 60 {
				f.f.now = f.f.now.Add(5 * time.Second)
				require.NoError(t, c.NodeAgent.Update().SetLastHeartbeatAt(f.f.now).Exec(t.Context()))
				_, e := f.r.Report(t.Context(), f.ids[0], first)
				require.NoError(t, e)
			}
			// A new repository/worker reuses the original membership, health instant and batch size.
			f.r = NewNodeUpgradeRepo(f.f.agents.Store, f.f.tasks.System, f.r.Catalog)
			for range n + 2 {
				e := f.tick(t)
				if e == nil {
					break
				}
				var deferred *biz.TaskDeferred
				require.ErrorAs(t, e, &deferred)
				queued := c.UpgradeTarget.Query().Where(upgradetarget.BatchIDEQ(p.Id), upgradetarget.StatusEQ("QUEUED")).Order(upgradetarget.ByPosition()).AllX(t.Context())
				require.LessOrEqual(t, len(queued), int(p.BatchSize))
				for _, target := range queued {
					f.healthy(t, target.NodeID)
				}
			}
			got, e := f.r.Get(t.Context(), p.Id)
			require.NoError(t, e)
			require.Equal(t, "SUCCEEDED", got.Status)
			require.Len(t, got.Targets, n)
			for i, target := range got.Targets {
				want := 0
				if i > 0 {
					want = 1 + (i-1)/int(p.BatchSize)
				}
				require.Equal(t, uint32(want), target.BatchNumber)
			}
		})
	}
}
func TestM308ExactHealthTimeoutOfflineCancellationAndReadOnly(t *testing.T) {
	for _, mode := range []string{"timeout", "offline", "cancel", "readonly", "disabled-before-start"} {
		t.Run(mode, func(t *testing.T) {
			c := enttest.NewEntClientForTest(t).Client()
			f := m308Repository(t, c, "sqlite3", 2)
			p := f.create(t)
			if mode == "cancel" {
				row, e := f.f.tasks.System.GetSystemTask(t.Context(), p.TaskId)
				require.NoError(t, e)
				_, e = f.f.tasks.System.CancelTask(t.Context(), &pb.CancelSystemTaskRequest{Id: row.Id, Revision: row.Revision})
				require.NoError(t, e)
				require.NoError(t, f.r.Reconcile(t.Context()))
				got, e := f.r.Get(t.Context(), p.Id)
				require.NoError(t, e)
				require.Equal(t, "CANCELLED", got.Status)
				require.Zero(t, c.NodeTask.Query().CountX(t.Context()))
				return
			}
			require.ErrorAs(t, f.tick(t), new(*biz.TaskDeferred))
			task, e := f.f.tasks.ClaimNodeTask(t.Context(), f.ids[0])
			require.NoError(t, e)
			q := &api.UpgradeStatusRequest{TargetId: p.Targets[0].Id, TaskId: task.Id, LeaseRevision: task.LeaseRevision, Stage: "STARTED", Version: "1.9.0"}
			if mode == "disabled-before-start" {
				require.NoError(t, c.Node.UpdateOneID(f.ids[0]).SetStatus(node.StatusDISABLED).Exec(t.Context()))
				reply, e := f.r.Report(t.Context(), f.ids[0], q)
				require.NoError(t, e)
				require.Equal(t, "CANCEL", reply.Action)
				require.Nil(t, c.UpgradeTarget.GetX(t.Context(), q.TargetId).StartedAt)
				return
			}
			_, e = f.r.Report(t.Context(), f.ids[0], q)
			require.NoError(t, e)
			started := f.f.now
			if mode == "readonly" {
				require.NoError(t, c.LicenseRuntime.UpdateOneID(1).SetBlockedReason("SUSPENDED").Exec(t.Context()))
				_, e = f.r.Report(t.Context(), f.ids[0], q)
				require.True(t, biz.IsLicenseReadOnly(e))
				_, e = f.r.Create(t.Context(), &pb.CreateNodeUpgradeRequest{RequestId: uuid.NewString(), Version: "1.10.0", NodeIds: f.ids})
				require.True(t, biz.IsLicenseReadOnly(e))
				return
			}
			if mode == "offline" {
				f.f.now = f.f.now.Add(61 * time.Second)
				require.ErrorAs(t, f.tick(t), new(*biz.UpgradeFailed))
				return
			}
			for range 59 {
				f.f.now = f.f.now.Add(5 * time.Second)
				require.NoError(t, c.NodeAgent.Update().SetLastHeartbeatAt(f.f.now).Exec(t.Context()))
				_, e = f.r.Report(t.Context(), f.ids[0], q)
				require.NoError(t, e)
			}
			f.f.now = started.Add(5 * time.Minute)
			reply, e := f.r.Report(t.Context(), f.ids[0], q)
			require.NoError(t, e)
			require.Equal(t, "ROLLBACK", reply.Action)
		})
	}
}

// U-046 / R-NODE-07: every source is checked before the single atomic plan commit.
func TestM308MixedSourceRejectionIdempotencyAndLease(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m308Repository(t, c, "sqlite3", 2)
	require.NoError(t, c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(f.ids[1])).SetAgentVersion("dev").Exec(t.Context()))
	q := &pb.CreateNodeUpgradeRequest{RequestId: uuid.NewString(), Version: "1.10.0", NodeIds: f.ids}
	_, e := f.r.Create(t.Context(), q)
	require.Error(t, e)
	require.Zero(t, c.UpgradeBatch.Query().CountX(t.Context()))
	require.NoError(t, c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(f.ids[1])).SetAgentVersion("1.9.0").Exec(t.Context()))
	p, e := f.r.Create(t.Context(), q)
	require.NoError(t, e)
	same, e := f.r.Create(t.Context(), q)
	require.NoError(t, e)
	require.Equal(t, p.Id, same.Id)
	q.Version = "1.9.0"
	_, e = f.r.Create(t.Context(), q)
	require.Error(t, e)
	require.ErrorAs(t, f.tick(t), new(*biz.TaskDeferred))
	task, e := f.f.tasks.ClaimNodeTask(t.Context(), f.ids[0])
	require.NoError(t, e)
	start := &api.UpgradeStatusRequest{TargetId: p.Targets[0].Id, TaskId: task.Id, LeaseRevision: task.LeaseRevision, Stage: "STARTED", Version: "1.9.0"}
	_, e = f.r.Report(t.Context(), f.ids[0], start)
	require.NoError(t, e)
	f.f.now = f.f.now.Add(time.Minute)
	_, e = f.r.Report(t.Context(), f.ids[0], start)
	require.Error(t, e, "exact lease boundary does not renew stale ownership")
	require.NoError(t, c.NodeAgent.Update().SetLastHeartbeatAt(f.f.now).Exec(t.Context()))
	require.ErrorAs(t, f.tick(t), new(*biz.UpgradeFailed))
	start.Stage = "ROLLED_BACK"
	reply, e := f.r.Report(t.Context(), f.ids[0], start)
	require.NoError(t, e)
	require.Equal(t, "COMPLETE", reply.Action, "rollback receipt can converge an expired lease without replaying upgrade effects")
}
