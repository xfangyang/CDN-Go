package data

import (
	"context"
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/enttest"
	"github.com/stretchr/testify/require"
)

// M4-04/R-LIC-05/U-057: a refused second transaction cannot manufacture a create/update/delete fact.
func TestM404StandardDNSSecondTransactionLicenceDenial(t *testing.T) {
	for _, operation := range []string{"create", "update", "delete"} {
		t.Run(operation, func(t *testing.T) {
			f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
			c := f.repo.Nodes.client
			if operation != "create" {
				_, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
				require.NoError(t, e)
				require.NoError(t, f.run(t, f.claim(t)))
			}
			d := f.desired("192.0.2.20")
			if operation == "delete" {
				d = f.desired("192.0.2.10")
				d.Operation = "DELETE"
			}
			s, e := f.repo.Enqueue(f.ctx, d)
			require.NoError(t, e)
			license, _ := m206Runtime(t, m202Repository(t, c, "sqlite3"))
			fired := false
			c.DNSRecordState.Use(func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
					v, e := next.Mutate(ctx, m)
					if e != nil {
						return v, e
					}
					value, ok := m.Field("intent_generation")
					if !fired && ok && value != uint64(0) {
						fired = true
						f.repo.Nodes.License = license
						f.repo.System.License = license
						license.InstallWriteGuard()
					}
					return v, e
				})
			})
			beforeCreates, beforeUpdates, beforeDeletes := f.provider.creates, f.provider.updates, f.provider.deletes
			job := f.claim(t)
			runErr := f.repo.Execute(f.ctx, job)
			require.True(t, biz.IsLicenseReadOnly(runErr))
			require.True(t, fired)
			current := c.DNSRecordState.GetX(f.ctx, s.ID)
			require.Zero(t, current.IntentGeneration)
			require.Empty(t, current.IntentOperation)
			require.Empty(t, current.IntentJSON)
			require.Equal(t, beforeCreates, f.provider.creates)
			require.Equal(t, beforeUpdates, f.provider.updates)
			require.Equal(t, beforeDeletes, f.provider.deletes)
			require.NoError(t, f.repo.System.FinishTask(f.ctx, job, f.now, runErr, ""))
		})
	}
}

// M4-04/R-LIC-05: the state exception permits only the complete empty-intent receipt.
func TestM404DNSStateNoEffectReceiptWhitelist(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	ctx := biz.WithTaskLifecycle(t.Context())
	reset := func() *ent.DNSRecordStateUpdateOne {
		return c.DNSRecordState.UpdateOneID(1).SetIntentGeneration(0).SetIntentOperation("").ClearIntentJSON()
	}
	require.True(t, licenseMutationExempt(ctx, reset().Mutation()))
	require.False(t, licenseMutationExempt(t.Context(), reset().Mutation()))
	mutations := []ent.Mutation{c.DNSRecordState.UpdateOneID(1).SetIntentGeneration(0).Mutation(), c.DNSRecordState.UpdateOneID(1).SetIntentGeneration(0).SetIntentOperation("").Mutation(), reset().SetIntentGeneration(1).Mutation(), reset().SetIntentOperation("UPSERT").Mutation(), reset().SetProviderRecordID("FAKE_OTHER").Mutation(), reset().SetDesiredGeneration(2).Mutation(), reset().SetWrittenGeneration(2).Mutation(), reset().SetReadbackGeneration(2).Mutation(), reset().SetDesiredJSON([]byte(`{}`)).Mutation(), reset().SetAppliedJSON([]byte(`{}`)).Mutation(), reset().SetRootDomainID(2).Mutation(), reset().SetDNSAccountID(2).Mutation(), reset().SetNodeIds([]uint64{2}).Mutation(), reset().SetTaskID(2).Mutation()}
	batch := reset().Mutation()
	batch.SetOp(ent.OpUpdate)
	mutations = append(mutations, batch)
	for _, m := range mutations {
		require.False(t, licenseMutationExempt(ctx, m), m.Fields())
	}
}
