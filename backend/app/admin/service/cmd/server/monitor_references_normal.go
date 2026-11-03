//go:build !development || !m405_review

package main

import "cdn-go/app/admin/service/internal/data"

// Production references remain the actual empty M5 source; no runtime fixture binding exists.
func configureMonitorFixtureReferences(_ *data.LineGroupRepo) {}
