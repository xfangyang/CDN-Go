//go:build integration

package data

import (
	"testing"

	"cdn-go/app/admin/service/internal/data/ent/packagechange"

	"github.com/stretchr/testify/require"
)

// R-PKG-20 and U-066: live change evidence protects the previous binding.
// Historical change rows allow normal DNS inventory and publication.
func TestM511PostgresPackageChangeLineReferences(t *testing.T) {
	f := newM506(t)
	bought, _ := m511Start(t, f, "0", "")
	target := m511Plan(t, f, "TEST ONLY M511 references new primary", "0", f.backup.Id, nil, 0)
	repo := NewPackageChangeRepo(f.purchase, nil, &m511Switch{target: f.nodes[1].ID})
	preview := m511Preview(t, f, repo, m511Customer, bought.Term.UserPackageId, target.Id, false)
	result, err := m511Apply(f, repo, m511Customer, m511Confirm(preview))
	require.NoError(t, err)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(f.plan.Id).SetLineGroupID(f.backup.Id).ClearBackupLineGroupID().Exec(f.ctx))

	refs := NewPackageLineReferences(f.dns.repo)
	roots, err := refs.Roots(f.ctx, f.c, f.group.Id)
	require.NoError(t, err)
	require.Equal(t, []uint64{f.dns.root.Id}, roots)
	require.NoError(t, f.c.PackageChange.UpdateOneID(result.Change.ID).SetStatus(packagechange.StatusCOMPLETED).Exec(f.ctx))

	roots, err = refs.Roots(f.ctx, f.c, f.group.Id)
	require.NoError(t, err)
	require.Empty(t, roots)
	roots, err = refs.PublishingRoots(f.ctx, f.c, f.backup.Id)
	require.NoError(t, err)
	require.Equal(t, []uint64{f.dns.root.Id}, roots)
}
