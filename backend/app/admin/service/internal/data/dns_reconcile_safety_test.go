package data

import (
	"context"
	"errors"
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

// U-062/R-DNS-02: legitimate managed siblings are distinct from an extra foreign answer.
func TestM404ManagedSiblingsAndForeignExtra(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	first, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	require.NoError(t, f.run(t, f.claim(t)))
	d := f.desired("192.0.2.20")
	d.Key = "FAKE_M404_SECOND_NATIVE"
	_, e = f.repo.Enqueue(f.ctx, d)
	require.NoError(t, e)
	require.NoError(t, f.run(t, f.claim(t)))
	rows := m404Scan(t, f)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.Equal(t, "REFERENCED", row.Classification)
	}
	foreign := d.Record
	foreign.ID = "FAKE_EXTRA"
	foreign.ZoneID = "zone-1"
	foreign.Enabled = true
	foreign.Values = []string{"192.0.2.99"}
	f.provider.rows[foreign.ID] = foreign
	rows = m404Scan(t, f)
	for _, row := range rows {
		require.Equal(t, "REPAIR_UPDATE", row.Classification)
		require.Equal(t, "FOREIGN_RECORD", row.BlockedReason)
		require.Empty(t, row.AllowedAction)
		require.Contains(t, row.ActualJson, "192.0.2.99")
	}
	delete(f.provider.rows, foreign.ID)
	s := f.repo.Nodes.client.DNSRecordState.GetX(f.ctx, first.ID)
	drift := f.provider.rows[s.ProviderRecordID]
	drift.Values = []string{"192.0.2.88"}
	f.provider.rows[drift.ID] = drift
	rows = m404Scan(t, f)
	task := m404Apply(t, f, rows[0])
	f.provider.rows[foreign.ID] = foreign
	require.Error(t, m404Run(t, f, task.Id))
	require.Zero(t, f.provider.updates, "a queued approval also commits the full same-name object set")
}

// M4-04/R-DNS-03: approval, generation and durable queue are one atomic transaction.
func TestM404ApprovalOutboxRollback(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	c := f.repo.Nodes.client
	s, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	rows := m404Scan(t, f)
	c.Outbox.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if m.Op().Is(ent.OpCreate) {
				return nil, errors.New("FAKE_M404_ATOMIC_ROLLBACK")
			}
			return next.Mutate(ctx, m)
		})
	})
	_, e = f.repo.ApplyReconcile(f.ctx, &pb.ApplyDNSReconcileRequest{RootDomainId: f.root.Id, RowKey: rows[0].RowKey, Action: "ADD", ObjectDigest: rows[0].ObjectDigest, Confirmed: true}, 1)
	require.Error(t, e)
	require.Equal(t, s.DesiredGeneration, c.DNSRecordState.GetX(f.ctx, s.ID).DesiredGeneration)
	require.Zero(t, c.DNSReconcileAction.Query().CountX(f.ctx))
	require.Zero(t, f.provider.creates)
}

// R-LIC-05: changing the licence before the second transaction stores a narrow zero-effect receipt.
func TestM404LicenceChangesBeforeEffectTransaction(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	c := f.repo.Nodes.client
	license, _ := m206Runtime(t, m202Repository(t, c, "sqlite3"))
	r := dnsprovider.Record{ID: "FAKE_LICENSE_ORPHAN", ZoneID: "zone-1", Name: "license.example.co.uk", Type: "A", Values: []string{"192.0.2.40"}, TTL: 600, Line: "DEFAULT", Enabled: true}
	f.provider.rows[r.ID] = r
	rows := m404Scan(t, f)
	task := m404Apply(t, f, rows[0])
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
				f.repo.Nodes.License = license
				f.repo.System.License = license
				license.InstallWriteGuard()
			}
			return v, e
		})
	})
	job := f.claim(t)
	err := f.repo.Execute(f.ctx, job)
	require.True(t, biz.IsLicenseReadOnly(err))
	require.True(t, fired)
	require.Zero(t, f.provider.deletes)
	a := c.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(task.Id)).OnlyX(f.ctx)
	require.False(t, a.IntentStarted)
	_, e := f.repo.ApplyReconcile(f.ctx, &pb.ApplyDNSReconcileRequest{RootDomainId: f.root.Id, RowKey: rows[0].RowKey, Action: "DELETE", ObjectDigest: rows[0].ObjectDigest, Confirmed: true}, 1)
	require.True(t, biz.IsLicenseReadOnly(e))
	require.NoError(t, f.repo.System.FinishTask(f.ctx, job, f.now, err, ""))
	require.Zero(t, f.provider.deletes)
}

// R-LIC-05: the new resource lifecycle exception cannot grant any business mutation.
func TestM404NoEffectReceiptMutationWhitelist(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	ctx := biz.WithTaskLifecycle(t.Context())
	good := c.DNSReconcileAction.UpdateOneID(1).SetIntentStarted(false).Mutation()
	require.True(t, licenseMutationExempt(ctx, good))
	require.False(t, licenseMutationExempt(t.Context(), good))
	deleted := c.DNSReconcileAction.UpdateOneID(1).SetIntentStarted(false).Mutation()
	deleted.SetOp(ent.OpDeleteOne)
	mutations := []ent.Mutation{c.DNSReconcileAction.UpdateOneID(1).SetIntentStarted(true).Mutation(), c.DNSReconcileAction.Update().SetIntentStarted(false).Mutation(), deleted, c.DNSReconcileAction.Create().Mutation(), c.DNSReconcileAction.UpdateOneID(1).SetIntentStarted(false).SetReadbackConfirmed(true).Mutation(), c.DNSReconcileAction.UpdateOneID(1).SetIntentStarted(false).SetActorID(1).Mutation(), c.DNSReconcileAction.UpdateOneID(1).SetIntentStarted(false).SetRootDomainID(2).Mutation(), c.DNSReconcileAction.UpdateOneID(1).SetIntentStarted(false).SetDNSAccountID(2).Mutation(), c.DNSReconcileAction.UpdateOneID(1).SetIntentStarted(false).SetObjectDigest("FAKE").Mutation(), c.DNSReconcileAction.UpdateOneID(1).SetIntentStarted(false).SetApprovalJSON([]byte(`{}`)).Mutation(), c.DNSReconcileAction.UpdateOneID(1).SetIntentStarted(false).SetOutboxID(2).Mutation()}
	for _, m := range mutations {
		require.False(t, licenseMutationExempt(ctx, m), m.Fields())
	}
}

// U-021/R-DNS-07: cancelling an uncertain known-ID delete permits only a read-only successor.
func TestM404CancelledOrphanReadOnlyRecovery(t *testing.T) {
	for _, present := range []bool{false, true} {
		t.Run(map[bool]string{false: "absent", true: "still_present"}[present], func(t *testing.T) {
			f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
			c := f.repo.Nodes.client
			r := dnsprovider.Record{ID: "FAKE_CANCELLED_ORPHAN", ZoneID: "zone-1", Name: "cancelled.example.co.uk", Type: "A", Values: []string{"192.0.2.50"}, TTL: 600, Line: "DEFAULT", Enabled: true}
			f.provider.rows[r.ID] = r
			rows := m404Scan(t, f)
			task := m404Apply(t, f, rows[0])
			f.provider.loseDelete = true
			require.Error(t, m404Run(t, f, task.Id))
			if present {
				f.provider.rows[r.ID] = r
			}
			o := c.Outbox.GetX(f.ctx, task.Id)
			_, e := f.repo.System.CancelTask(f.ctx, &pb.CancelSystemTaskRequest{Id: o.ID, Revision: o.Revision})
			require.NoError(t, e)
			page, e := f.repo.ListDNSFailures(f.ctx, &paging.PagingRequest{})
			require.NoError(t, e)
			var cancelled *pb.DNSFailure
			for _, item := range page.Items {
				if item.Task.Id == task.Id {
					cancelled = item
				}
			}
			require.NotNil(t, cancelled)
			require.True(t, cancelled.Retryable)
			require.True(t, cancelled.RecoveryOnly)
			next, e := f.repo.RetryDNSFailure(f.ctx, &pb.RetryDNSFailureRequest{Id: task.Id, Revision: cancelled.Task.Revision})
			require.NoError(t, e)
			_, e = f.repo.RetryDNSFailure(f.ctx, &pb.RetryDNSFailureRequest{Id: task.Id, Revision: cancelled.Task.Revision})
			require.Error(t, e, "a historical approval cannot create a second successor")
			a := c.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(next.Id)).OnlyX(f.ctx)
			require.Equal(t, "VERIFY_DELETE", a.Action)
			err := m404Run(t, f, next.Id)
			if present {
				require.Error(t, err)
				require.False(t, c.DNSReconcileAction.GetX(f.ctx, a.ID).ReadbackConfirmed)
			} else {
				require.NoError(t, err)
				require.NoError(t, f.repo.DeleteRoot(f.ctx, f.root.Id))
			}
			require.Equal(t, 1, f.provider.deletes)
			require.Equal(t, outbox.StatusCANCELLED, c.Outbox.GetX(f.ctx, task.Id).Status)
		})
	}
}

// M7-02 真机修正 / R-DNS-03: an approved reconcile action (cdn_dns_reconcile_action row) holds no node or
// line reference, so it must not make the fail-closed reference guards reject line and package reads.
func TestM702ReconcileActionRowDoesNotBlockReferenceGuards(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	c := f.repo.Nodes.client
	r := dnsprovider.Record{ID: "FAKE_M702_ORPHAN", ZoneID: "zone-1", Name: "m702.example.co.uk", Type: "A", Values: []string{"192.0.2.41"}, TTL: 600, Line: "DEFAULT", Enabled: true}
	f.provider.rows[r.ID] = r
	rows := m404Scan(t, f)
	m404Apply(t, f, rows[0])
	require.Equal(t, 1, c.DNSReconcileAction.Query().CountX(f.ctx))
	refs := &DNSNodeReferences{DNS: f.repo}
	require.NoError(t, refs.unknown(f.ctx, c))
	require.NoError(t, checkDNSFutureReferences(f.ctx, c, "sqlite3", nil))
}
