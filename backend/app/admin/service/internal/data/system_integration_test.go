//go:build integration

package data

import (
	"context"
	"github.com/stretchr/testify/require"
	"sync"
	"testing"
)

func TestM204PostgresSystemTransactions(t *testing.T) {
	runM204SystemData(t, idempotencyPostgres(t, true), "postgres")
}
func TestM204PostgresNotificationConsent_U028(t *testing.T) {
	runM204NotificationConsent(t, idempotencyPostgres(t, true), "postgres")
}
func TestM204PostgresConcurrentNotificationIntent(t *testing.T) {
	core := m202Repository(t, idempotencyPostgres(t, true), "postgres")
	repo := NewSystemRepo(core)
	customer := m204CreateCustomer(t, core, "test-only-concurrent-notification", true)
	m204Subscribe(t, repo, customer.UserId, true)
	var group sync.WaitGroup
	results := make(chan NotificationQueueResult, 6)
	failures := make(chan error, 6)
	for range 6 {
		group.Go(func() {
			result, err := repo.QueueNotification(context.Background(), m204Event(customer.UserId, "test-only-same-event"))
			results <- result
			failures <- err
		})
	}
	group.Wait()
	close(results)
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}
	var id uint64
	for result := range results {
		require.True(t, result.Queued)
		if id == 0 {
			id = result.TaskID
		}
		require.Equal(t, id, result.TaskID)
	}
}
