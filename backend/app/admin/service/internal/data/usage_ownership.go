package data

import (
	"context"
	"time"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/stream"
)

// ResourceUsageOwnership is the production usage ownership source for
// websites and 四层转发 rules. A report is authorized when the resource
// exists (deleted rows included, for late reports). The owner is the
// resource's user and package at the end of the minute; a minute before
// creation or ending after deletion keeps only raw telemetry (two zero IDs).
// Default: route authorization does not replay historical placement; the
// reporting agent is already authenticated and active. / U-077, U-086, R-STREAM-04
type ResourceUsageOwnership struct{}

var _ UsageOwnershipSource = ResourceUsageOwnership{}

func (ResourceUsageOwnership) Owner(ctx context.Context, client *ent.Client, _ uint64, kind string, id uint64, asOf time.Time) (uint64, uint64, bool, error) {
	var userID, packageID uint64
	var created time.Time
	var deleted *time.Time
	switch kind {
	case "site":
		row, err := client.Site.Query().Where(site.IDEQ(id)).Only(ctx)
		if ent.IsNotFound(err) {
			return 0, 0, false, nil
		}
		if err != nil {
			return 0, 0, false, err
		}
		userID, packageID, created, deleted = row.UserID, row.UserPackageID, row.CreatedAt, row.DeletedAt
	case "stream":
		row, err := client.Stream.Query().Where(stream.IDEQ(id)).Only(ctx)
		if ent.IsNotFound(err) {
			return 0, 0, false, nil
		}
		if err != nil {
			return 0, 0, false, err
		}
		userID, packageID, created, deleted = row.UserID, row.UserPackageID, row.CreatedAt, row.DeletedAt
	default:
		return 0, 0, false, nil
	}
	if asOf.Before(created) || (deleted != nil && deleted.Before(asOf)) {
		return 0, 0, true, nil
	}
	return userID, packageID, true, nil
}
