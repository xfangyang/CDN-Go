package data

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/esfirewall"
	"github.com/stretchr/testify/require"
)

func TestM307FirewallProjectsRegisteredIPsAcrossAllStates(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m302Repository(t, c, "sqlite3")
	ctx := enttest.NewSystemViewerCtx(t.Context())
	id, e := f.agents.RegisterAgent(ctx, f.request(t, "F"))
	require.NoError(t, e)
	n := c.Node.GetX(ctx, id)
	c.NodeIP.Create().SetNodeID(id).SetIP("192.0.2.177").SetEnabled(false).SaveX(ctx)
	c.Node.Create().SetAreaID(f.area).SetMainIP("192.0.2.222").SaveX(ctx) // No registered identity: excluded.
	r := NewNodeESFirewallRepo(f.agents.Store, f.tasks.System, esfirewall.Config{Mode: esfirewall.Managed, MasterIPs: []string{"127.0.0.1", "::1"}})
	for _, status := range []node.Status{node.StatusPENDING_INIT, node.StatusENABLED, node.StatusDISABLED, node.StatusDELETING} {
		require.NoError(t, c.Node.UpdateOne(n).SetStatus(status).Exec(ctx))
		desired, e := r.desired(ctx, c)
		require.NoError(t, e)
		require.Equal(t, []string{"127.0.0.1", "192.0.2.177", n.MainIP, "::1"}, desired.SourceIPs)
	}
	require.NoError(t, c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(id)).SetCredentialRevokedAt(f.now).Exec(ctx))
	desired, e := r.desired(ctx, c)
	require.NoError(t, e)
	require.Equal(t, []string{"127.0.0.1", "::1"}, desired.SourceIPs)
	require.NoError(t, c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(id)).ClearCredentialRevokedAt().Exec(ctx))
	require.NoError(t, c.Node.UpdateOne(n).SetDeletedAt(f.now).Exec(ctx))
	desired, e = r.desired(ctx, c)
	require.NoError(t, e)
	require.Equal(t, []string{"127.0.0.1", "::1"}, desired.SourceIPs)
}

func TestM307FirewallManagedReadbackFailureExternalAndReadonly(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m302Repository(t, c, "sqlite3")
	ctx := enttest.NewSystemViewerCtx(t.Context())
	id, e := f.agents.RegisterAgent(ctx, f.request(t, "F"))
	require.NoError(t, e)
	n := c.Node.GetX(ctx, id)
	_, job := m307KeyOperation(t, c, f.agents.Secrets, n, nodelifecycleoperation.ActionINITIALIZE, "COMPLETE", f.now)
	r := NewNodeESFirewallRepo(f.agents.Store, f.tasks.System, esfirewall.Config{Mode: esfirewall.Managed, MasterIPs: []string{"127.0.0.1"}})
	jobCtx := WithNodeESKeyJob(ctx, job)
	require.Error(t, r.Sync(jobCtx))
	state, e := r.State(ctx)
	require.NoError(t, e)
	require.Equal(t, "FAILED", state.Status)
	desired, e := r.desired(ctx, c)
	require.NoError(t, e)
	raw, e := json.Marshal(struct {
		esfirewall.Desired
		Readback bool `json:"readback"`
	}{desired, true})
	require.NoError(t, e)
	root, e := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, e)
	driver, marker := filepath.Join(root, "TEST_ONLY_ADAPTER"), filepath.Join(root, "runs")
	require.NoError(t, os.WriteFile(driver, []byte("#!/bin/sh\ncat >/dev/null\nprintf run >> '"+marker+"'\nprintf '%s\\n' '"+string(raw)+"'\n"), 0700))
	r.Config.Driver = driver
	require.NoError(t, r.Sync(jobCtx))
	state, e = r.State(ctx)
	require.NoError(t, e)
	require.Equal(t, "APPLIED", state.Status)
	require.Equal(t, desired.SHA256, state.AppliedSHA256)
	stale := *job
	stale.Revision++
	require.Error(t, r.Sync(WithNodeESKeyJob(ctx, &stale)))
	require.NoError(t, c.SystemTask.UpdateOneID(job.ID).SetCancelRequestedAt(f.now).Exec(ctx))
	var cancellation *biz.TaskCancellation
	require.ErrorAs(t, r.Sync(jobCtx), &cancellation)
	require.NoError(t, c.SystemTask.UpdateOneID(job.ID).ClearCancelRequestedAt().Exec(ctx))
	r.Config.Mode, r.Config.Driver = esfirewall.External, ""
	require.NoError(t, r.Sync(jobCtx))
	state, e = r.State(ctx)
	require.NoError(t, e)
	require.Equal(t, "EXTERNALLY_MANAGED", state.Status)
	r.Config.Mode, r.Config.Driver = esfirewall.Managed, driver
	f.license.Now = func() time.Time { return f.now.Add(40 * 24 * time.Hour) }
	require.True(t, biz.IsLicenseReadOnly(r.Sync(jobCtx)))
	runs, e := os.ReadFile(marker)
	require.NoError(t, e)
	require.Equal(t, "run", string(runs), "readonly/stale lease must not run a driver")
}

func TestM307FirewallPeriodicIntentUsesExistingQueue(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m302Repository(t, c, "sqlite3")
	ctx := enttest.NewSystemViewerCtx(t.Context())
	r := NewNodeESFirewallRepo(f.agents.Store, f.tasks.System, esfirewall.Config{Mode: esfirewall.Managed, MasterIPs: []string{"127.0.0.1"}})
	require.NoError(t, r.Merge(ctx))
	require.NoError(t, r.Merge(ctx))
	require.Equal(t, 1, c.Outbox.Query().Where(outbox.TypeEQ(biz.ESFirewallTask)).CountX(ctx))
	job, e := f.tasks.System.ClaimTask(ctx, f.now, []string{biz.ESFirewallTask})
	require.NoError(t, e)
	require.NotNil(t, job)
	require.Error(t, r.Execute(ctx, job), "missing managed driver cannot report success")
	state, e := r.State(ctx)
	require.NoError(t, e)
	require.Equal(t, "FAILED", state.Status)
	row := c.Outbox.GetX(ctx, job.ID)
	require.Equal(t, outbox.StatusRUNNING, row.Status, "executor never creates a parallel task lifecycle")
	root, e := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, e)
	r.Config.Driver = filepath.Join(root, "TEST_ONLY_PERIODIC_ADAPTER")
	require.NoError(t, os.WriteFile(r.Config.Driver, []byte("#!/bin/sh\nexec sed 's/}$/,\"readback\":true}/'\n"), 0700))
	require.NoError(t, c.SystemTask.UpdateOneID(job.ID).SetCancelRequestedAt(f.now).Exec(ctx))
	var cancellation *biz.TaskCancellation
	require.ErrorAs(t, r.Execute(ctx, job), &cancellation)
	require.NoError(t, c.SystemTask.UpdateOneID(job.ID).ClearCancelRequestedAt().Exec(ctx))
	require.NoError(t, r.Execute(ctx, job))
	require.NoError(t, f.tasks.System.FinishTask(ctx, job, f.now, nil, ""))
	require.NoError(t, r.Merge(ctx))
	require.NoError(t, r.Merge(ctx))
	require.Equal(t, 1, c.Outbox.Query().Where(outbox.TypeEQ(biz.ESFirewallTask)).CountX(ctx), "unchanged confirmed inventory must not create recurring tasks")
	registeredID, e := f.agents.RegisterAgent(ctx, f.request(t, "G"))
	require.NoError(t, e)
	require.NoError(t, r.Merge(ctx))
	require.Equal(t, 2, c.Outbox.Query().Where(outbox.TypeEQ(biz.ESFirewallTask)).CountX(ctx), "a new registration changes the real inventory projection")
	second, e := f.tasks.System.ClaimTask(ctx, f.now, []string{biz.ESFirewallTask})
	require.NoError(t, e)
	require.NotNil(t, second)
	require.NoError(t, r.Execute(ctx, second))
	require.NoError(t, f.tasks.System.FinishTask(ctx, second, f.now, nil, ""))
	require.NoError(t, c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(registeredID)).SetCredentialRevokedAt(f.now).Exec(ctx))
	require.NoError(t, r.Merge(ctx))
	require.Equal(t, 3, c.Outbox.Query().Where(outbox.TypeEQ(biz.ESFirewallTask)).CountX(ctx), "A to B to A is a real new transition, even though an old A task exists")
	require.NoError(t, r.Merge(ctx))
	third, e := f.tasks.System.ClaimTask(ctx, f.now, []string{biz.ESFirewallTask})
	require.NoError(t, e)
	require.NotNil(t, third)
	require.NoError(t, r.Execute(ctx, third))
	require.NoError(t, f.tasks.System.FinishTask(ctx, third, f.now, nil, ""))
	require.NoError(t, r.Merge(ctx))
	require.Equal(t, 3, c.Outbox.Query().Where(outbox.TypeEQ(biz.ESFirewallTask)).CountX(ctx))
}

func TestM307FirewallBadConfigurationIsAnIsolatedTask(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m302Repository(t, c, "sqlite3")
	ctx := enttest.NewSystemViewerCtx(t.Context())
	r := NewNodeESFirewallRepo(f.agents.Store, f.tasks.System, esfirewall.Config{Mode: esfirewall.Managed})
	require.NoError(t, r.Merge(ctx), "missing trusted MASTER_IPS must not stop the shared dispatcher")
	require.NoError(t, r.Merge(ctx))
	require.Equal(t, 1, c.Outbox.Query().Where(outbox.TypeEQ(biz.ESFirewallTask)).CountX(ctx))
	job, e := f.tasks.System.ClaimTask(ctx, f.now, []string{biz.ESFirewallTask})
	require.NoError(t, e)
	require.NotNil(t, job)
	require.ErrorContains(t, r.Execute(ctx, job), "ES_FIREWALL_CONFIGURATION_INVALID")
	row, e := firewallSetting(ctx, c)
	require.NoError(t, e)
	require.Equal(t, "FAILED", row.ValueJSON["Status"])
	require.NoError(t, f.tasks.System.FinishTask(ctx, job, f.now, os.ErrNotExist, ""))
	require.Equal(t, outbox.StatusRETRY, c.Outbox.GetX(ctx, job.ID).Status)
}

func TestM307FirewallTerminalIntentDoesNotRestartWindowOrBypassCancel(t *testing.T) {
	for _, terminal := range []string{"FAILED", "CANCELLED"} {
		t.Run(terminal, func(t *testing.T) {
			c := enttest.NewEntClientForTest(t).Client()
			f := m302Repository(t, c, "sqlite3")
			ctx := enttest.NewSystemViewerCtx(t.Context())
			r := NewNodeESFirewallRepo(f.agents.Store, f.tasks.System, esfirewall.Config{Mode: esfirewall.Managed})
			require.NoError(t, r.Merge(ctx))
			job, e := f.tasks.System.ClaimTask(ctx, f.now, []string{biz.ESFirewallTask})
			require.NoError(t, e)
			require.NotNil(t, job)
			require.False(t, c.SystemTask.GetX(ctx, job.ID).FailureAlert, "ordinary sync failures must retain the existing one-time failure alarm")
			if terminal == "CANCELLED" {
				require.NoError(t, f.tasks.System.FinishTask(ctx, job, f.now, nil, "TASK_CANCELLED"))
			} else {
				err := r.Execute(ctx, job)
				require.Error(t, err)
				require.NoError(t, f.tasks.System.FinishTask(ctx, job, f.now, err, ""))
				require.Equal(t, "ES_FIREWALL_SYNC_FAILED", c.Outbox.GetX(ctx, job.ID).LastError)
				claimed, e := f.tasks.System.ClaimTask(ctx, f.now.Add(25*time.Hour), []string{biz.ESFirewallTask})
				require.NoError(t, e)
				require.Nil(t, claimed)
				require.Equal(t, "ES_FIREWALL_RETRY_DEADLINE", c.Outbox.GetX(ctx, job.ID).LastError)
				require.Equal(t, 1, c.NotificationTask.Query().CountX(ctx))
			}
			before := c.Outbox.GetX(ctx, job.ID)
			require.Equal(t, terminal, string(before.Status))
			for range 3 {
				require.NoError(t, r.Merge(ctx))
			}
			after := c.Outbox.GetX(ctx, job.ID)
			require.Equal(t, before.FirstFailedAt, after.FirstFailedAt)
			require.Equal(t, before.Revision, after.Revision)
			require.Equal(t, before.Status, after.Status)
			require.Equal(t, 1, c.Outbox.Query().Where(outbox.TypeEQ(biz.ESFirewallTask)).CountX(ctx), "scheduler ticks must not revive a terminal intent")
			if terminal == "FAILED" {
				require.Equal(t, 1, c.NotificationTask.Query().CountX(ctx), "terminal ticks must not duplicate the failure alarm")
			}
			r.Config.MasterIPs = []string{"127.0.0.1"} // A real trusted input change may create a new intent.
			require.NoError(t, r.Merge(ctx))
			require.Equal(t, 2, c.Outbox.Query().Where(outbox.TypeEQ(biz.ESFirewallTask)).CountX(ctx))
		})
	}
}
