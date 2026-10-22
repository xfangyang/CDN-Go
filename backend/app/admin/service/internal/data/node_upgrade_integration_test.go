//go:build integration && !m308_review

package data

import "testing"

// R-NODE-07: the normal integration gate uses an isolated PostgreSQL, never a skipped review-only branch.
func TestM308PostgresCanaryAndRollback(t *testing.T) {
	runM308Canary(t, idempotencyPostgres(t), "postgres")
}
