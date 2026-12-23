package data

import (
	"context"
	"testing"

	"cdn-go/pkg/dnsprovider"

	"github.com/stretchr/testify/require"
)

// Behaves like the real providers: only an exact zone name answers, and a name
// that could not be a zone is refused outright.
type exactZoneProvider struct {
	dnsprovider.Provider
	zone  string
	deny  bool
	asked []string
}

func (p *exactZoneProvider) FindZone(_ context.Context, name string) (dnsprovider.Zone, error) {
	p.asked = append(p.asked, name)
	if p.deny {
		return dnsprovider.Zone{}, &dnsprovider.Error{Kind: dnsprovider.Unauthorized}
	}
	if name != p.zone {
		return dnsprovider.Zone{}, &dnsprovider.Error{Kind: dnsprovider.NotFound}
	}
	return dnsprovider.Zone{ID: "1", Name: name}, nil
}

// M6-06 / R-CERT-03: DNS-01 and automatic resolution find the zone that holds a
// full record name, including challenge and wildcard names.
func TestRCERT03FindManagingZone(t *testing.T) {
	for _, name := range []string{"example.test", "www.example.test", "a.b.example.test.", "*.example.test", "_acme-challenge.img.example.test."} {
		p := &exactZoneProvider{zone: "example.test"}
		zone, err := findManagingZone(t.Context(), p, name)
		require.NoError(t, err, name)
		require.Equal(t, "example.test", zone.Name)
		for _, asked := range p.asked {
			require.NotContains(t, asked, "_")
			require.NotContains(t, asked, "*")
		}
	}
	_, err := findManagingZone(t.Context(), &exactZoneProvider{zone: "other.test"}, "www.example.test")
	require.Equal(t, dnsprovider.NotFound, err.(*dnsprovider.Error).Kind)
	_, err = findManagingZone(t.Context(), &exactZoneProvider{deny: true}, "www.example.test")
	require.Equal(t, dnsprovider.Unauthorized, err.(*dnsprovider.Error).Kind)
}
