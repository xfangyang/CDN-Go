//go:build integration && m404_review

package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"context"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"testing"
)

// R-LIC-05/U-057: actual licence-row/inventory locks still permit only a proven zero-effect receipt.
func TestM404PostgresStandardReceiptDenial(t *testing.T) {
	db, c := m404PG(t, "receipt", true)
	m404Migrate(t, db)
	f := newM402(t, c, "postgres")
	s, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	license, _ := m206Runtime(t, m202Repository(t, c, "postgres"))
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
	job := f.claim(t)
	err := f.repo.Execute(f.ctx, job)
	require.True(t, biz.IsLicenseReadOnly(err))
	require.True(t, fired)
	current := c.DNSRecordState.GetX(f.ctx, s.ID)
	require.Zero(t, current.IntentGeneration)
	require.Empty(t, current.IntentOperation)
	require.Empty(t, current.IntentJSON)
	require.Empty(t, current.ProviderRecordID)
	require.Zero(t, f.provider.creates)
	require.NoError(t, f.repo.System.FinishTask(f.ctx, job, f.now, err, ""))
}

// R-DNS-07/U-057: a real committed producer between PostgreSQL fences does not inherit a false uncertain create.
func TestM404PostgresSupersededNoEffectReceipt(t *testing.T) {
	db, _ := m404PG(t, "superseded", true)
	m404Migrate(t, db)
	driver := &m404CommitBoundaryDriver{Driver: entsql.OpenDB(dialect.Postgres, db)}
	c := ent.NewClient(ent.Driver(driver))
	runM404SupersedingBetweenWriteFences(t, c, driver, "postgres", false)
}
