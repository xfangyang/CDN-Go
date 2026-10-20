//go:build integration

package data

import "testing"

// M2-07 / R-AUTH-08 / R-STAT-01: replay real migrations and verify ownership/absence using PostgreSQL.
func TestM207PostgresPortalSummaries(t *testing.T) {
	runM207PortalData(t, idempotencyPostgres(t, true))
}
