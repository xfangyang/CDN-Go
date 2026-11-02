package data

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/enttest"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
)

// Test-only commit boundary: the legitimate producer runs after the old intent
// commits and before the old invocation can acquire its second inventory fence.
type m404CommitBoundaryDriver struct {
	dialect.Driver
	afterCommit func()
}

func (d *m404CommitBoundaryDriver) Tx(ctx context.Context) (dialect.Tx, error) {
	tx, e := d.Driver.Tx(ctx)
	if e != nil {
		return nil, e
	}
	return &m404CommitBoundaryTx{Tx: tx, owner: d}, nil
}

type m404CommitBoundaryTx struct {
	dialect.Tx
	owner *m404CommitBoundaryDriver
}

func (tx *m404CommitBoundaryTx) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	ex, ok := tx.Tx.(interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	})
	if !ok {
		return nil, fmt.Errorf("test transaction lacks ExecContext")
	}
	return ex.ExecContext(ctx, q, args...)
}
func (tx *m404CommitBoundaryTx) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	ex, ok := tx.Tx.(interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	})
	if !ok {
		return nil, fmt.Errorf("test transaction lacks QueryContext")
	}
	return ex.QueryContext(ctx, q, args...)
}

func (tx *m404CommitBoundaryTx) Commit() error {
	if e := tx.Tx.Commit(); e != nil {
		return e
	}
	fn := tx.owner.afterCommit
	tx.owner.afterCommit = nil
	if fn != nil {
		fn()
	}
	return nil
}

func m404BoundarySQLite(t *testing.T) (*ent.Client, *m404CommitBoundaryDriver) {
	t.Helper()
	db, e := sql.Open("sqlite", fmt.Sprintf("file:m404_boundary_%d?mode=memory&cache=shared&_pragma=foreign_keys(1)", time.Now().UnixNano()))
	require.NoError(t, e)
	driver := &m404CommitBoundaryDriver{Driver: entsql.OpenDB(dialect.SQLite, db)}
	c := ent.NewClient(ent.Driver(driver))
	t.Cleanup(func() { require.NoError(t, c.Close()) })
	enttest.CreateSQLiteSchema(t, c)
	return c, driver
}

// R-DNS-07/U-057: advancing desired does not change the identity of a proven unattempted old intent.
func TestM404SupersedingBetweenWriteFences(t *testing.T) {
	for _, replaceIntent := range []bool{false, true} {
		t.Run(map[bool]string{false: "clear_only_old_fact", true: "preserve_new_fact"}[replaceIntent], func(t *testing.T) {
			c, driver := m404BoundarySQLite(t)
			runM404SupersedingBetweenWriteFences(t, c, driver, "sqlite3", replaceIntent)
		})
	}
}
func runM404SupersedingBetweenWriteFences(t *testing.T, c *ent.Client, driver *m404CommitBoundaryDriver, dialect string, replaceIntent bool) {
	t.Helper()
	f := newM402(t, c, dialect)
	s, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	var next *ent.DNSRecordState
	armed := false
	c.DNSRecordState.Use(func(mutate ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			v, e := mutate.Mutate(ctx, m)
			if e != nil {
				return v, e
			}
			value, ok := m.Field("intent_generation")
			if !armed && ok && value == s.DesiredGeneration {
				armed = true
				driver.afterCommit = func() {
					var err error
					next, err = f.repo.Enqueue(f.ctx, f.desired("192.0.2.20"))
					require.NoError(t, err)
					if replaceIntent {
						c.DNSRecordState.UpdateOne(next).SetIntentGeneration(next.DesiredGeneration).SetIntentOperation("UPSERT").SetIntentJSON(next.DesiredJSON).SaveX(f.ctx)
					}
				}
			}
			return v, e
		})
	})
	old := f.claim(t)
	runErr := f.run(t, old)
	var cancelled *biz.TaskCancellation
	require.ErrorAs(t, runErr, &cancelled)
	require.Equal(t, "DNS_GENERATION_SUPERSEDED", cancelled.Reason)
	require.True(t, armed)
	require.NotNil(t, next)
	require.Zero(t, f.provider.creates)
	current := c.DNSRecordState.GetX(f.ctx, s.ID)
	require.Equal(t, next.DesiredGeneration, current.DesiredGeneration)
	require.Equal(t, next.TaskID, current.TaskID)
	require.JSONEq(t, string(next.DesiredJSON), string(current.DesiredJSON))
	require.Empty(t, current.ProviderRecordID)
	if replaceIntent {
		require.Equal(t, next.DesiredGeneration, current.IntentGeneration)
		require.JSONEq(t, string(next.DesiredJSON), string(current.IntentJSON))
		return
	}
	require.Zero(t, current.IntentGeneration)
	require.Empty(t, current.IntentJSON)
	require.NoError(t, m404Run(t, f, next.TaskID))
	require.Equal(t, 1, f.provider.creates)
	current = c.DNSRecordState.GetX(f.ctx, s.ID)
	require.Equal(t, current.DesiredGeneration, current.ReadbackGeneration)
	require.Equal(t, []string{"192.0.2.20"}, f.provider.rows[current.ProviderRecordID].Values)
}
