package data

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsreconcileaction"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/dnsprovider"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type m404ReadFailureProvider struct {
	dnsprovider.Provider
	fail *bool
}

func (p m404ReadFailureProvider) ListRecords(ctx context.Context, z dnsprovider.Zone, f dnsprovider.RecordFilter) ([]dnsprovider.Record, error) {
	if *p.fail {
		return nil, &dnsprovider.Error{Kind: dnsprovider.Transport}
	}
	return p.Provider.ListRecords(ctx, z, f)
}

func m404Scan(t *testing.T, f *m402Fixture) []*pb.DNSReconcileItem {
	t.Helper()
	q := &paging.PagingRequest{NoPaging: boolptr(true), FilteringType: &paging.PagingRequest_Query{Query: `{"root_domain_id":"` + strconv.FormatUint(f.root.Id, 10) + `"}`}}
	result, e := f.repo.ListReconcile(f.ctx, q)
	require.NoError(t, e)
	return result.Items
}
func boolptr(b bool) *bool { return &b }
func m404Apply(t *testing.T, f *m402Fixture, item *pb.DNSReconcileItem) *pb.CdnSystemTask {
	t.Helper()
	job, e := f.repo.ApplyReconcile(f.ctx, &pb.ApplyDNSReconcileRequest{RootDomainId: f.root.Id, RowKey: item.RowKey, Action: item.AllowedAction, ObjectDigest: item.ObjectDigest, Confirmed: true}, 1)
	require.NoError(t, e)
	return job
}
func m404Run(t *testing.T, f *m402Fixture, id uint64) error {
	t.Helper()
	for i := 0; i < 30; i++ {
		job, e := f.repo.System.ClaimTask(f.ctx, f.now, []string{biz.DNSRecordTaskType})
		require.NoError(t, e)
		require.NotNil(t, job)
		e = f.run(t, job)
		if job.ID == id {
			return e
		}
		var cancellation *biz.TaskCancellation
		require.True(t, errors.As(e, &cancellation), "only superseded jobs may precede the selected action")
	}
	t.Fatal("job not reached")
	return nil
}

// R-DNS-02/03/05/07/U-062: zero-write scan, exact missing-name creation and approved drift.
func TestM404ReconcileRepair(t *testing.T) {
	runM404Repair(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM404Repair(t *testing.T, c *ent.Client, driver string) {
	f := newM402(t, c, driver)
	s, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	rows := m404Scan(t, f)
	require.Len(t, rows, 1)
	require.Equal(t, "REPAIR_ADD", rows[0].Classification)
	require.Equal(t, "ADD", rows[0].AllowedAction)
	require.Zero(t, f.provider.creates)
	job := m404Apply(t, f, rows[0])
	require.Zero(t, f.provider.creates, "API only enqueues")
	require.NoError(t, m404Run(t, f, job.Id))
	require.Equal(t, 1, f.provider.creates)
	state := c.DNSRecordState.GetX(f.ctx, s.ID)
	require.Equal(t, state.DesiredGeneration, state.ReadbackGeneration)
	r := f.provider.rows[state.ProviderRecordID]
	r.Values = []string{"192.0.2.99"}
	f.provider.rows[r.ID] = r
	rows = m404Scan(t, f)
	require.Equal(t, "UPDATE", rows[0].AllowedAction)
	job = m404Apply(t, f, rows[0])
	require.NoError(t, m404Run(t, f, job.Id))
	require.Equal(t, 1, f.provider.updates)
	require.Equal(t, []string{"192.0.2.10"}, f.provider.rows[r.ID].Values)
	rows = m404Scan(t, f)
	require.Equal(t, "REFERENCED", rows[0].Classification)
	// A vanished original ID can only be replaced after the whole name is absent.
	delete(f.provider.rows, r.ID)
	rows = m404Scan(t, f)
	require.Equal(t, "ADD", rows[0].AllowedAction)
	job = m404Apply(t, f, rows[0])
	require.NoError(t, m404Run(t, f, job.Id))
	require.Equal(t, 2, f.provider.creates)
	newState := c.DNSRecordState.GetX(f.ctx, s.ID)
	require.NotEqual(t, state.ProviderRecordID, newState.ProviderRecordID)
	// All approval receipts remain linked to durable outbox history.
	require.Equal(t, 3, c.DNSReconcileAction.Query().CountX(f.ctx))
	require.Zero(t, newState.IntentGeneration)
}

// R-DNS-03/U-057/U-062: complete previews, stale generations and foreign identities cannot be approved.
func TestM404ForeignStaleAndUncertain(t *testing.T) {
	runM404Safety(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM404Safety(t *testing.T, c *ent.Client, driver string) {
	f := newM402(t, c, driver)
	d := f.desired("192.0.2.10")
	s, e := f.repo.Enqueue(f.ctx, d)
	require.NoError(t, e)
	rows := m404Scan(t, f)
	stale := rows[0]
	r := d.Record
	r.ID = "FAKE_FOREIGN"
	r.ZoneID = "zone-1"
	r.Enabled = true
	f.provider.rows[r.ID] = r
	rows = m404Scan(t, f)
	require.Equal(t, "FOREIGN_RECORD", rows[0].BlockedReason)
	require.Empty(t, rows[0].AllowedAction, "matching values do not claim a record")
	_, e = f.repo.ApplyReconcile(f.ctx, &pb.ApplyDNSReconcileRequest{RootDomainId: f.root.Id, RowKey: stale.RowKey, Action: "ADD", ObjectDigest: stale.ObjectDigest, Confirmed: true}, 1)
	require.Error(t, e)
	delete(f.provider.rows, r.ID)
	rows = m404Scan(t, f)
	job := m404Apply(t, f, rows[0])
	// A competing same-name object arriving after enqueue rejects before any creation.
	f.provider.rows[r.ID] = r
	require.Error(t, m404Run(t, f, job.Id))
	require.Zero(t, f.provider.creates)
	delete(f.provider.rows, r.ID)
	f.provider.loseCreate = true
	rows = m404Scan(t, f)
	job = m404Apply(t, f, rows[0])
	require.Error(t, m404Run(t, f, job.Id))
	require.Equal(t, 1, f.provider.creates)
	rows = m404Scan(t, f)
	require.Equal(t, "UNRESOLVED_INTENT", rows[0].BlockedReason)
	_, e = f.repo.ApplyReconcile(f.ctx, &pb.ApplyDNSReconcileRequest{RootDomainId: f.root.Id, RowKey: rows[0].RowKey, Action: "UPDATE", ObjectDigest: rows[0].ObjectDigest, Confirmed: true}, 1)
	require.Error(t, e)
	require.Empty(t, c.DNSRecordState.GetX(f.ctx, s.ID).ProviderRecordID)
	// Errors come from real DNS jobs, and retry does not clear the original intent.
	errorsPage, e := f.repo.ListDNSFailures(f.ctx, &paging.PagingRequest{})
	require.NoError(t, e)
	require.NotEmpty(t, errorsPage.Items)
	var failure *pb.DNSFailure
	for _, item := range errorsPage.Items {
		if item.Task.Id == job.Id {
			failure = item
		}
	}
	require.NotNil(t, failure)
	require.True(t, failure.Retryable)
	_, e = f.repo.RetryDNSFailure(f.ctx, &pb.RetryDNSFailureRequest{Id: job.Id, Revision: failure.Task.Revision})
	require.NoError(t, e)
	before := c.DNSRecordState.GetX(f.ctx, s.ID).IntentGeneration
	f.advance()
	require.Error(t, m404Run(t, f, job.Id))
	require.Equal(t, before, c.DNSRecordState.GetX(f.ctx, s.ID).IntentGeneration)
	require.Equal(t, 1, f.provider.creates)
}

// R-DNS-04/07: unique full native objects only, exact deletion and lost-response readback.
func TestM404OrphanDeletionAndRetry(t *testing.T) {
	runM404Orphan(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM404Orphan(t *testing.T, c *ent.Client, driver string) {
	f := newM402(t, c, driver)
	r := dnsprovider.Record{ID: "FAKE_ORPHAN", ZoneID: "zone-1", Name: "orphan.example.co.uk", Type: "A", Values: []string{"192.0.2.80", "192.0.2.81"}, TTL: 600, Line: "DEFAULT", Enabled: true, State: "ACTIVE"}
	f.provider.rows[r.ID] = r
	rows := m404Scan(t, f)
	require.Len(t, rows, 1)
	require.Equal(t, "DELETE", rows[0].AllowedAction)
	require.Contains(t, rows[0].ActualJson, "192.0.2.81")
	q := &pb.ApplyDNSReconcileRequest{RootDomainId: f.root.Id, RowKey: rows[0].RowKey, Action: "DELETE", ObjectDigest: rows[0].ObjectDigest}
	_, e := f.repo.ApplyReconcile(f.ctx, q, 1)
	require.Error(t, e, "each full object requires explicit confirmation")
	copy := r
	copy.ID = "FAKE_DUPLICATE"
	f.provider.rows[copy.ID] = copy
	rows = m404Scan(t, f)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.Empty(t, row.AllowedAction)
	}
	delete(f.provider.rows, copy.ID)
	rows = m404Scan(t, f)
	job := m404Apply(t, f, rows[0])
	require.Zero(t, f.provider.deletes)
	require.Zero(t, c.DNSRecordState.Query().CountX(f.ctx), "orphan deletion does not claim or bind a managed record")
	f.provider.loseDelete = true
	require.Error(t, m404Run(t, f, job.Id))
	require.Equal(t, 1, f.provider.deletes)
	f.advance()
	require.NoError(t, m404Run(t, f, job.Id))
	require.Equal(t, 1, f.provider.deletes)
	a := c.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(job.Id)).OnlyX(f.ctx)
	require.True(t, a.ReadbackConfirmed)
	require.True(t, a.IntentStarted)
	require.Empty(t, m404Scan(t, f))
	require.NoError(t, f.repo.DeleteRoot(f.ctx, f.root.Id))
	require.NoError(t, f.repo.DeleteAccount(f.ctx, f.account.Id))
}

// U-062: a queued overwrite cannot authorize a later provider-side change or a different ID.
func TestM404ApprovedSnapshotRaceAndTerminalRetry(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	s, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	require.NoError(t, f.run(t, f.claim(t)))
	state := f.repo.Nodes.client.DNSRecordState.GetX(f.ctx, s.ID)
	r := f.provider.rows[state.ProviderRecordID]
	r.Values = []string{"192.0.2.99"}
	f.provider.rows[r.ID] = r
	rows := m404Scan(t, f)
	job := m404Apply(t, f, rows[0])
	r.TTL++
	f.provider.rows[r.ID] = r
	require.Error(t, m404Run(t, f, job.Id))
	require.Zero(t, f.provider.updates)
	// A task superseded by a newer desired generation cannot be manually revived.
	_, e = f.repo.Enqueue(f.ctx, f.desired("192.0.2.20"))
	require.NoError(t, e)
	o := f.repo.Nodes.client.Outbox.GetX(f.ctx, job.Id)
	_, e = f.repo.RetryDNSFailure(f.ctx, &pb.RetryDNSFailureRequest{Id: o.ID, Revision: o.Revision})
	require.Error(t, e)
	// An ordinary failed task retries as a fresh job, while retaining the terminal receipt.
	g := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	ss, e := g.repo.Enqueue(g.ctx, g.desired("192.0.2.10"))
	require.NoError(t, e)
	g.provider.reject = true
	require.Error(t, g.run(t, g.claim(t)))
	old := g.repo.Nodes.client.Outbox.GetX(g.ctx, ss.TaskID)
	g.repo.Nodes.client.Outbox.UpdateOne(old).SetStatus(outbox.StatusFAILED).SaveX(g.ctx)
	old = g.repo.Nodes.client.Outbox.GetX(g.ctx, ss.TaskID)
	g.provider.reject = false
	next, e := g.repo.RetryDNSFailure(g.ctx, &pb.RetryDNSFailureRequest{Id: old.ID, Revision: old.Revision})
	require.NoError(t, e)
	require.NotEqual(t, old.ID, next.Id)
	require.NoError(t, m404Run(t, g, next.Id))
	require.Equal(t, outbox.StatusFAILED, g.repo.Nodes.client.Outbox.GetX(g.ctx, old.ID).Status)
	var snap biz.DNSReconcileSnapshot
	raw, e := json.Marshal(snap)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "FAKE_M402_TOKEN")
}

// R-DNS-04/U-057: pre-effect failures clear only an intent known not to have crossed the boundary.
func TestM404OrphanSecondFencePreEffectFailures(t *testing.T) {
	for _, scenario := range []string{"object_changed", "cancelled", "read_failed", "lease_expired"} {
		t.Run(scenario, func(t *testing.T) {
			f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
			c := f.repo.Nodes.client
			r := dnsprovider.Record{ID: "FAKE_ORPHAN_FENCE", ZoneID: "zone-1", Name: "fence.example.co.uk", Type: "A", Values: []string{"192.0.2.70"}, TTL: 600, Line: "DEFAULT", Enabled: true}
			f.provider.rows[r.ID] = r
			rows := m404Scan(t, f)
			task := m404Apply(t, f, rows[0])
			failReads := false
			original := f.repo.BuildProvider
			f.repo.BuildProvider = func(config dnsprovider.Config) (dnsprovider.Provider, error) {
				p, e := original(config)
				return m404ReadFailureProvider{Provider: p, fail: &failReads}, e
			}
			fired := false
			c.DNSReconcileAction.Use(func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
					v, e := next.Mutate(ctx, m)
					if e != nil {
						return v, e
					}
					value, ok := m.Field("intent_started")
					if !fired && ok && value == true {
						fired = true
						switch scenario {
						case "object_changed":
							changed := f.provider.rows[r.ID]
							changed.TTL++
							f.provider.rows[r.ID] = changed
						case "cancelled":
							typed := m.(*ent.DNSReconcileActionMutation)
							if e = typed.Client().SystemTask.UpdateOneID(task.Id).SetCancelRequestedAt(f.now).Exec(ctx); e != nil {
								return nil, e
							}
						case "read_failed":
							failReads = true
						case "lease_expired":
							f.advance()
						}
					}
					return v, e
				})
			})
			job := f.claim(t)
			runErr := f.repo.Execute(f.ctx, job)
			require.Error(t, runErr)
			require.True(t, fired)
			require.Zero(t, f.provider.deletes)
			a := c.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(task.Id)).OnlyX(f.ctx)
			require.False(t, a.IntentStarted, "no delete call occurred; do not manufacture an unresolved external fact")
			failReads = false
			if scenario != "lease_expired" {
				reason := ""
				var cancelled *biz.TaskCancellation
				if errors.As(runErr, &cancelled) {
					reason = cancelled.Reason
				}
				require.NoError(t, f.repo.System.FinishTask(f.ctx, job, f.now, runErr, reason))
			}
			// Cancellation/retry eligibility remains explicit; retiring the unexecuted job permits a fresh approval.
			o := c.Outbox.GetX(f.ctx, task.Id)
			if !biz.TaskTerminal(string(o.Status)) {
				_, e := f.repo.System.CancelTask(f.ctx, &pb.CancelSystemTaskRequest{Id: o.ID, Revision: o.Revision})
				require.NoError(t, e)
				if scenario == "lease_expired" {
					_, e = f.repo.System.ClaimTask(f.ctx, f.now, []string{biz.DNSRecordTaskType})
					require.NoError(t, e)
				}
			}
			rows = m404Scan(t, f)
			require.Len(t, rows, 1)
			require.Equal(t, "DELETE", rows[0].AllowedAction)
			newTask := m404Apply(t, f, rows[0])
			require.NoError(t, m404Run(t, f, newTask.Id))
			require.Equal(t, 1, f.provider.deletes)
		})
	}
}

// U-057/R-DNS-07: failed approved creation retries retain the old fact and need no second effect after recovery.
func TestM404TerminalApprovalRetryAfterUnknownRecovery(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	c := f.repo.Nodes.client
	s, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	rows := m404Scan(t, f)
	task := m404Apply(t, f, rows[0])
	f.provider.loseCreate = true
	require.Error(t, m404Run(t, f, task.Id))
	o := c.Outbox.GetX(f.ctx, task.Id)
	c.Outbox.UpdateOne(o).SetStatus(outbox.StatusFAILED).SaveX(f.ctx)
	o = c.Outbox.GetX(f.ctx, task.Id)
	next, e := f.repo.RetryDNSFailure(f.ctx, &pb.RetryDNSFailureRequest{Id: o.ID, Revision: o.Revision})
	require.NoError(t, e)
	preview, e := f.repo.PreviewOwnership(f.ctx, &pb.PreviewDNSOwnershipRequest{Id: s.ID, ProviderRecordId: "native-1"})
	require.NoError(t, e)
	_, e = f.repo.ConfirmOwnership(f.ctx, &pb.ConfirmDNSOwnershipRequest{Id: s.ID, ProviderRecordId: preview.ProviderRecordId, ExpectedGeneration: preview.ExpectedGeneration, IntentGeneration: preview.IntentGeneration, ObjectDigest: preview.ObjectDigest, Confirmed: true}, 1)
	require.NoError(t, e)
	require.NoError(t, m404Run(t, f, next.Id))
	current := c.DNSRecordState.GetX(f.ctx, s.ID)
	require.Equal(t, current.DesiredGeneration, current.ReadbackGeneration)
	require.Equal(t, 1, f.provider.creates)
	require.Zero(t, f.provider.updates)
	require.Equal(t, outbox.StatusFAILED, c.Outbox.GetX(f.ctx, task.Id).Status)
}

// R-DNS-04/07: successor readback resolves one immutable orphan intent chain without replaying DELETE.
func TestM404FailedOrphanRetryResolvesOriginalFact(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	c := f.repo.Nodes.client
	r := dnsprovider.Record{ID: "FAKE_FAILED_ORPHAN", ZoneID: "zone-1", Name: "failed-orphan.example.co.uk", Type: "A", Values: []string{"192.0.2.80"}, TTL: 600, Line: "DEFAULT", Enabled: true}
	f.provider.rows[r.ID] = r
	rows := m404Scan(t, f)
	task := m404Apply(t, f, rows[0])
	f.provider.loseDelete = true
	require.Error(t, m404Run(t, f, task.Id))
	o := c.Outbox.GetX(f.ctx, task.Id)
	c.Outbox.UpdateOne(o).SetStatus(outbox.StatusFAILED).SaveX(f.ctx)
	o = c.Outbox.GetX(f.ctx, task.Id)
	require.Error(t, f.repo.DeleteRoot(f.ctx, f.root.Id), "terminal status cannot erase an unresolved deletion fact")
	next, e := f.repo.RetryDNSFailure(f.ctx, &pb.RetryDNSFailureRequest{Id: o.ID, Revision: o.Revision})
	require.NoError(t, e)
	require.NoError(t, m404Run(t, f, next.Id))
	require.Equal(t, 1, f.provider.deletes)
	for _, a := range c.DNSReconcileAction.Query().AllX(f.ctx) {
		require.True(t, a.ReadbackConfirmed)
	}
	require.Equal(t, outbox.StatusFAILED, c.Outbox.GetX(f.ctx, task.Id).Status)
	require.NoError(t, f.repo.DeleteRoot(f.ctx, f.root.Id))
	require.NoError(t, f.repo.DeleteAccount(f.ctx, f.account.Id))
}
