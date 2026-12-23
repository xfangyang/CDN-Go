//go:build integration

package data

import (
	"context"

	"cdn-go/pkg/dnsprovider"
)

// The m402 fake hosting exactly one zone.
type zonedProvider struct {
	*m402AccountProvider
	zone string
}

func (p *zonedProvider) FindZone(ctx context.Context, name string) (dnsprovider.Zone, error) {
	if name != p.zone {
		return dnsprovider.Zone{}, &dnsprovider.Error{Kind: dnsprovider.NotFound}
	}
	return p.m402AccountProvider.FindZone(ctx, name)
}
