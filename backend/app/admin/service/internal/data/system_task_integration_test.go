//go:build integration

package data

import (
	atlasMigrate "ariga.io/atlas/sql/migrate"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/systemtask"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/migrate"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func TestM205MigrationPreservesExistingOutbox(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := context.Background()
	old := fstest.MapFS{}
	var inputs []atlasMigrate.File
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") || strings.HasPrefix(entry.Name(), "0005_") {
			continue
		}
		raw, e := fs.ReadFile(migrations.Files, entry.Name())
		require.NoError(t, e)
		old[entry.Name()] = &fstest.MapFile{Data: raw}
		inputs = append(inputs, atlasMigrate.NewLocalFile(entry.Name(), raw))
	}
	hash, err := atlasMigrate.NewHashFile(inputs)
	require.NoError(t, err)
	manifest, err := hash.MarshalText()
	require.NoError(t, err)
	old["atlas.sum"] = &fstest.MapFile{Data: manifest}
	previous, err := migrate.New(old, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, previous.Apply(ctx, db))
	var id uint64
	require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO cdn_outbox(type,event_key,payload_ciphertext,status,attempts,next_attempt_at,first_failed_at,last_error,revision,created_at,updated_at) VALUES('MAIL','test-only-old-intent','test-only-ciphertext','RETRY',4,now()+interval '1 minute',now()-interval '1 hour','SMTP_DELIVERY_FAILED',9,now(),now()) RETURNING id`).Scan(&id))
	current, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, current.Apply(ctx, db))
	var status, key string
	var attempts int
	var revision uint64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT o.status,o.attempts,o.revision,t.idempotency_key FROM cdn_outbox o JOIN cdn_system_task t ON t.outbox_id=o.id AND t.id=o.id WHERE o.id=$1`, id).Scan(&status, &attempts, &revision, &key))
	require.Equal(t, "RETRY", status)
	require.Equal(t, 4, attempts)
	require.Equal(t, uint64(9), revision)
	require.Equal(t, "test-only-old-intent", key)
	require.NoError(t, current.Apply(ctx, db))
}

func TestM205PostgresLifecycle_R_TASK_01(t *testing.T) {
	runM205TaskLifecycle(t, NewSystemRepo(m202Repository(t, idempotencyPostgres(t, true), "postgres")))
}
func TestM205PostgresConcurrentClaimsAndCancellation(t *testing.T) {
	r := NewSystemRepo(m202Repository(t, idempotencyPostgres(t, true), "postgres"))
	ctx := context.Background()
	now := r.Now()
	id := m205Task(t, r, "test-only-concurrent-claim", biz.TaskOptions{})
	var group sync.WaitGroup
	claimed := make(chan *biz.TaskJob, 8)
	errs := make(chan error, 8)
	for range 8 {
		group.Go(func() { job, err := r.ClaimTask(ctx, now, nil); claimed <- job; errs <- err })
	}
	group.Wait()
	close(claimed)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	var job *biz.TaskJob
	for v := range claimed {
		if v != nil {
			require.Nil(t, job)
			job = v
		}
	}
	require.NotNil(t, job)
	require.Equal(t, id, job.ID)
	// Simulate a dead process: recovery does not depend on successful Redis enqueue.
	next, err := r.ClaimTask(ctx, now.Add(biz.TaskLease), nil)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Greater(t, next.Revision, job.Revision)
	require.Error(t, r.FinishTask(ctx, job, now.Add(biz.TaskLease), nil, ""))
	require.NoError(t, r.FinishTask(ctx, next, now.Add(biz.TaskLease), nil, ""))
	// Business write + outbox + metadata roll back together after a later database failure.
	before, err := r.client.Outbox.Query().Count(ctx)
	require.NoError(t, err)
	require.Error(t, r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.Outbox.Create().SetEventKey("test-only-rollback").SetPayloadCiphertext("test-only-fake-ciphertext").SetNextAttemptAt(now).Save(ctx)
		if err != nil {
			return err
		}
		if err = RecordSystemTaskTx(ctx, tx, row, biz.TaskOptions{}); err != nil {
			return err
		}
		return errors.New("test-only-business-rollback")
	}))
	after, err := r.client.Outbox.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, before, after)
	exists, err := r.client.SystemTask.Query().Where(systemtask.IdempotencyKeyEQ("test-only-rollback")).Exist(ctx)
	require.NoError(t, err)
	require.False(t, exists)
	// Reclaim honours the original first-failure deadline, never resets it to process startup.
	_, err = r.ClaimTask(ctx, now.Add(48*time.Hour), nil)
	require.NoError(t, err)
}
