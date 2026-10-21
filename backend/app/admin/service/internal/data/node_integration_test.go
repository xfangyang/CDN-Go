//go:build integration

package data

import "testing"

func TestM301PostgresInventoryTransactions(t *testing.T) {
	runM301Inventory(t, idempotencyPostgres(t), "postgres")
}
func TestM301PostgresInstallTokenBindings(t *testing.T) {
	runM301InstallToken(t, idempotencyPostgres(t), "postgres")
}
func TestM301PostgresAgentSecretRotation(t *testing.T) {
	runM301NodeSecret(t, idempotencyPostgres(t), "postgres")
}
