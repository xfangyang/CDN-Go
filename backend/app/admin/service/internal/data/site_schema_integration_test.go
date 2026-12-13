//go:build integration

package data

import (
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/sitedomain"

	"github.com/stretchr/testify/require"
)

// S1 / R-SITE-01: live domains are globally unique; a soft-deleted site
// releases its domains for reuse. R-SITE-02 stores settings as an owned copy.
func TestS1PostgresSiteDomainUniqueness(t *testing.T) {
	f := newM506(t)
	a := f.open(t, m506Customer, 72*time.Hour)
	b := f.open(t, m506Other, 72*time.Hour)

	create := func(owner uint32, pkg *ent.UserPackage) *ent.Site {
		s, err := f.c.Site.Create().SetUserID(uint64(owner)).SetUserPackageID(pkg.ID).
			SetSettings([]byte(`{"origin":{"addresses":["192.0.2.10"]}}`)).Save(f.ctx)
		require.NoError(t, err)
		return s
	}
	first := create(m506Customer, a)
	require.Equal(t, []int{80}, first.HTTPPorts)
	require.NoError(t, f.c.SiteDomain.Create().SetSiteID(first.ID).SetDomain("www.example.test").Exec(f.ctx))

	second := create(m506Other, b)
	err := f.c.SiteDomain.Create().SetSiteID(second.ID).SetDomain("www.example.test").Exec(f.ctx)
	require.True(t, ent.IsConstraintError(err), "R-SITE-01 duplicate live domain must be rejected: %v", err)

	// A wildcard is a different domain value and may coexist with an exact one. / R-SITE-11
	require.NoError(t, f.c.SiteDomain.Create().SetSiteID(second.ID).SetDomain("*.example.test").SetIsWildcard(true).Exec(f.ctx))

	// Soft delete the first site together with its domains; the domain becomes reusable.
	now := time.Now().UTC()
	require.NoError(t, f.c.Site.UpdateOneID(first.ID).SetStatus("DISABLED").SetDeletedAt(now).Exec(f.ctx))
	n, err := f.c.SiteDomain.Update().Where(sitedomain.SiteID(first.ID)).SetDeletedAt(now).Save(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.NoError(t, f.c.SiteDomain.Create().SetSiteID(second.ID).SetDomain("www.example.test").Exec(f.ctx))

	// A deleted site must be disabled (check constraint).
	err = f.c.Site.UpdateOneID(second.ID).SetDeletedAt(now).Exec(f.ctx)
	require.Error(t, err)
}
