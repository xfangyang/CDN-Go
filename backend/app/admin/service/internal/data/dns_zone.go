package data

import (
	"context"
	"errors"
	"strings"

	"cdn-go/pkg/dnsprovider"
)

// findManagingZone returns the zone of this account that holds name. Providers
// only answer for an exact zone name, so parents are tried from the longest
// down; labels such as "_acme-challenge" or "*" can never start a zone.
// An account that simply does not host the name yields NotFound; a refused or
// unreachable provider yields that error instead.
func findManagingZone(ctx context.Context, p dnsprovider.Provider, name string) (dnsprovider.Zone, error) {
	labels := strings.Split(strings.TrimSuffix(strings.ToLower(name), "."), ".")
	first := 0
	for i, label := range labels {
		if label == "*" || strings.HasPrefix(label, "_") {
			first = i + 1
		}
	}
	var failed error
	for i := first; i <= len(labels)-2; i++ {
		zone, err := p.FindZone(ctx, strings.Join(labels[i:], "."))
		if err == nil {
			return zone, nil
		}
		if ctx.Err() != nil {
			return dnsprovider.Zone{}, ctx.Err()
		}
		var pe *dnsprovider.Error
		if failed == nil && errors.As(err, &pe) {
			switch pe.Kind {
			case dnsprovider.Unauthorized, dnsprovider.RateLimited, dnsprovider.Transport, dnsprovider.Remote:
				failed = err
			}
		}
	}
	if failed != nil {
		return dnsprovider.Zone{}, failed
	}
	return dnsprovider.Zone{}, &dnsprovider.Error{Kind: dnsprovider.NotFound, Operation: "FindZone", Code: "NOT_FOUND"}
}
