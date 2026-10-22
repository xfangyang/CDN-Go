package data

import (
	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestM307CancelledNodeTaskLeaseRecoveryAndReadonlyScope(t *testing.T) {
	ctx := t.Context()
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	system := f.r.System
	queue := func(key string, nodeID uint64) *agentpb.NodeTask {
		t.Helper()
		id, e := f.f.tasks.Queue(ctx, nodeID, key, "PURGE_URL", []byte(`{"TEST_ONLY":"cancelled lease fixture"}`), biz.TaskOptions{})
		require.NoError(t, e)
		claim, e := f.f.tasks.ClaimNodeTask(ctx, nodeID)
		require.NoError(t, e)
		require.NotNil(t, claim)
		require.Equal(t, id, claim.Id)
		return claim
	}
	expired := queue("TEST_ONLY_M307_EXPIRED_CANCEL", f.id)
	inflight := queue("TEST_ONLY_M307_VALID_CANCEL", f.id)
	successful := queue("TEST_ONLY_M307_COMPLETED_BEFORE_EXPIRY", f.id)
	require.NoError(t, c.Outbox.UpdateOneID(inflight.Id).SetLeaseUntil(f.f.now.Add(2*biz.TaskLease)).Exec(ctx))
	require.NoError(t, c.Outbox.UpdateOneID(successful.Id).SetLeaseUntil(f.f.now.Add(2*biz.TaskLease)).Exec(ctx))
	otherID, e := f.f.agents.RegisterAgent(ctx, f.f.request(t, "U"))
	require.NoError(t, e)
	require.NoError(t, c.Node.UpdateOneID(otherID).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Exec(ctx))
	uncancelled := queue("TEST_ONLY_M307_NOT_CANCELLED", otherID)
	mail, e := c.Outbox.Create().SetNextAttemptAt(f.f.now).SetType("MAIL").SetEventKey("TEST_ONLY_M307_OTHER_KIND").SetPayloadCiphertext("TEST_ONLY_NOT_A_REAL_SECRET").SetStatus(outbox.StatusRUNNING).SetLeaseUntil(f.f.now.Add(biz.TaskLease)).Save(ctx)
	require.NoError(t, e)
	require.NoError(t, system.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		return RecordSystemTaskTx(ctx, tx, mail, biz.TaskOptions{})
	}))
	// Create MAIL metadata in its own ordinary transaction, then request cancellation.
	require.NoError(t, c.SystemTask.UpdateOneID(mail.ID).SetCancelRequestedAt(f.f.now).Exec(ctx))
	events := []string{}
	lifecycle := NewNodeLifecycleRepo(f.r.Store, f.r, system, &m307Keys{events: &events})
	n := c.Node.GetX(ctx, f.id)
	_, e = lifecycle.Start(ctx, biz.NodeLifecycleInput{NodeID: f.id, Revision: n.Revision, Action: biz.NodeDisable})
	require.NoError(t, e)
	require.Equal(t, outbox.StatusRUNNING, c.Outbox.GetX(ctx, expired.Id).Status, "valid in-flight work is not immediately cancelled")
	f.f.now = expired.LeaseUntil.AsTime().Add(-time.Nanosecond)
	closed, e := system.RecoverCancelledNodeTasks(ctx, f.f.now)
	require.NoError(t, e)
	require.Zero(t, closed, "strict boundary preserves an effective lease")
	require.NoError(t, f.f.tasks.CompleteNodeTask(ctx, f.id, &agentpb.TaskResultRequest{Id: successful.Id, LeaseRevision: successful.LeaseRevision, Success: true, Result: []byte("TEST ONLY already completed")}), "in-flight result can converge while disabled")
	resultBefore := c.NodeTask.GetX(ctx, successful.Id)
	f.f.now = expired.LeaseUntil.AsTime()
	closed, e = system.RecoverCancelledNodeTasks(ctx, f.f.now)
	require.NoError(t, e)
	require.Equal(t, 1, closed, "exact expiry closes only cancelled NODE_TASK")
	ended := c.Outbox.GetX(ctx, expired.Id)
	require.Equal(t, outbox.StatusCANCELLED, ended.Status)
	require.Nil(t, ended.LeaseUntil)
	require.Greater(t, ended.Revision, expired.LeaseRevision)
	require.Equal(t, "NODE_TASK_CANCELLED_AFTER_LEASE", ended.LastError)
	require.Equal(t, outbox.StatusRUNNING, c.Outbox.GetX(ctx, inflight.Id).Status)
	require.Equal(t, outbox.StatusRUNNING, c.Outbox.GetX(ctx, uncancelled.Id).Status)
	require.Equal(t, outbox.StatusRUNNING, c.Outbox.GetX(ctx, mail.ID).Status)
	require.Equal(t, outbox.StatusSUCCEEDED, c.Outbox.GetX(ctx, successful.Id).Status)
	require.Error(t, f.f.tasks.CompleteNodeTask(ctx, f.id, &agentpb.TaskResultRequest{Id: expired.Id, LeaseRevision: expired.LeaseRevision, Success: true}), "late old-lease result cannot change cancellation or persist a result")
	require.Zero(t, c.NodeTask.GetX(ctx, expired.Id).ResultRevision)
	require.Empty(t, c.NodeTask.GetX(ctx, expired.Id).ResultHash)
	closed, e = system.RecoverCancelledNodeTasks(ctx, f.f.now)
	require.NoError(t, e)
	require.Zero(t, closed)
	// R-NODE-03: after deletion/revocation no Agent poll is possible; master still
	// converges this narrow bookkeeping operation under read-only licensing.
	require.NoError(t, c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(f.id)).SetCredentialRevokedAt(f.f.now).Exec(ctx))
	require.NoError(t, c.Node.UpdateOneID(f.id).SetStatus(node.StatusDELETING).SetDeletedAt(f.f.now).Exec(ctx))
	require.NoError(t, c.LicenseRuntime.UpdateOneID(1).SetBlockedReason("SUSPENDED").Exec(ctx))
	f.f.now = f.f.now.Add(2 * biz.TaskLease)
	closed, e = system.RecoverCancelledNodeTasks(ctx, f.f.now)
	require.NoError(t, e)
	require.Equal(t, 1, closed)
	require.Equal(t, outbox.StatusCANCELLED, c.Outbox.GetX(ctx, inflight.Id).Status)
	require.Equal(t, outbox.StatusRUNNING, c.Outbox.GetX(ctx, uncancelled.Id).Status)
	require.Equal(t, outbox.StatusRUNNING, c.Outbox.GetX(ctx, mail.ID).Status)
	require.Equal(t, node.StatusDELETING, c.Node.GetX(ctx, f.id).Status)
	require.NotNil(t, c.Node.GetX(ctx, f.id).DeletedAt)
	resultAfter := c.NodeTask.GetX(ctx, successful.Id)
	require.True(t, resultBefore.ResultCiphertext == resultAfter.ResultCiphertext)
	require.Equal(t, resultBefore.ResultHash, resultAfter.ResultHash)
	e = c.Node.UpdateOneID(otherID).SetName("TEST ONLY forbidden business write").Exec(biz.WithTaskLifecycle(ctx))
	require.True(t, biz.IsLicenseReadOnly(e))
	e = c.Outbox.Create().SetNextAttemptAt(f.f.now).SetType(biz.NodeTaskOutboxType).SetEventKey("TEST_ONLY_FORBIDDEN_NEW_WORK").SetPayloadCiphertext("TEST_ONLY").Exec(biz.WithTaskLifecycle(ctx))
	require.True(t, biz.IsLicenseReadOnly(e))
	require.Error(t, f.f.tasks.CompleteNodeTask(ctx, f.id, &agentpb.TaskResultRequest{Id: inflight.Id, LeaseRevision: inflight.LeaseRevision, Success: true}))
	closed, e = system.RecoverCancelledNodeTasks(ctx, f.f.now)
	require.NoError(t, e)
	require.Zero(t, closed)
}
