//go:build integration

package data

import "testing"

// M3-10/U-050: exercise transaction/advisory lock and per-node repair grants on real PG.
func TestM310PostgresCurrentRepairBinding(t *testing.T) {
	runM310CurrentBinding(t, idempotencyPostgres(t), "postgres")
}
