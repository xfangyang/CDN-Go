//go:build integration

package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"

	"github.com/stretchr/testify/require"
)

type m510PreviewResources struct{ t *testing.T }

func (m510PreviewResources) ReferenceTables() []string { return []string{"cdn_site_m510_fixture"} }

func (m510PreviewResources) References(ctx context.Context, client *ent.Client, packageID uint64) (_ []biz.PackageDeleteReference, err error) {
	rows, err := client.QueryContext(ctx, `
		SELECT kind, id, user_id, user_package_id, revision, name
		FROM cdn_site_m510_fixture WHERE user_package_id = $1 ORDER BY id DESC`, packageID)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var refs []biz.PackageDeleteReference
	for rows.Next() {
		var ref biz.PackageDeleteReference
		if err = rows.Scan(&ref.Kind, &ref.ID, &ref.UserID, &ref.PackageID, &ref.Revision, &ref.Name); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

func (r m510PreviewResources) DeleteTx(context.Context, *ent.Tx, biz.PackageDeleteReference, uint32) error {
	r.t.Error("preview must not invoke a resource deletion")
	return biz.UserPackageError("INVALID_REQUEST")
}

// M5-10 / R-PKG-13 / U-037: read real reference rows and refuse nonempty
// unadapted shapes, stale impact and cross-owner rows with no side effects.
func TestM510PostgresDeletePreviewRealAndUnknownReferences(t *testing.T) {
	f := newM502(t)
	ctx := f.dns.ctx
	pkg, other := f.open(t, 2101, time.Hour), f.open(t, 2102, time.Hour)
	const actor = uint32(1)
	exec := func(query string, args ...any) {
		t.Helper()
		require.NoError(t, f.dns.repo.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			_, err := tx.Client().ExecContext(ctx, query, args...)
			return err
		}))
	}
	outboxCount := f.c.Outbox.Query().CountX(ctx)
	changesCount := f.c.ChangeOutbox.Query().CountX(ctx)
	empty := NewPackageDeleteRepo(f.repo, nil)
	preview, err := empty.Preview(ctx, pkg.ID, biz.PackageDeleteOnly, actor)
	require.NoError(t, err)
	require.True(t, preview.Allowed)
	require.Equal(t, pkg.CnameFqdn, preview.CNAME)
	require.Empty(t, preview.Resources)
	require.NotEmpty(t, preview.Confirmation)

	exec(`CREATE TABLE cdn_site_m510_fixture (
		kind TEXT NOT NULL, id BIGINT NOT NULL PRIMARY KEY, user_id BIGINT NOT NULL,
		user_package_id BIGINT NOT NULL, revision BIGINT NOT NULL, name TEXT NOT NULL
	)`)
	preview, err = empty.Preview(ctx, pkg.ID, biz.PackageDeleteCascade, actor)
	require.NoError(t, err)
	require.Empty(t, preview.Resources, "an empty unadapted resource table is provably empty")
	add := func(id uint64, p *ent.UserPackage, user uint64, kind string) {
		t.Helper()
		exec(`INSERT INTO cdn_site_m510_fixture
			(kind,id,user_id,user_package_id,revision,name) VALUES ($1,$2,$3,$4,1,$5)`,
			kind, id, user, p.ID, "TEST ONLY M510 bound resource")
	}
	add(21, pkg, pkg.UserID, biz.PackageDeleteSite)
	add(22, pkg, pkg.UserID, biz.PackageDeleteStream)
	add(23, other, other.UserID, biz.PackageDeleteSite)
	_, err = empty.Preview(ctx, pkg.ID, biz.PackageDeleteOnly, actor)
	require.ErrorContains(t, err, biz.PackageDeleteReasonReferenceUnavailable)

	adapted := NewPackageDeleteRepo(f.repo, m510PreviewResources{t})
	preview, err = adapted.Preview(ctx, pkg.ID, biz.PackageDeleteOnly, actor)
	require.NoError(t, err)
	require.False(t, preview.Allowed)
	require.Equal(t, biz.PackageDeleteReasonReferences, preview.Reason)
	require.Empty(t, preview.Confirmation)
	require.Len(t, preview.Resources, 2)
	require.EqualValues(t, 21, preview.Resources[0].ID)
	require.EqualValues(t, 22, preview.Resources[1].ID)

	preview, err = adapted.Preview(ctx, pkg.ID, biz.PackageDeleteCascade, actor)
	require.NoError(t, err)
	require.True(t, preview.Allowed)
	require.NotEmpty(t, preview.Confirmation)
	add(24, pkg, pkg.UserID, biz.PackageDeleteSite)
	current, err := adapted.Preview(ctx, pkg.ID, biz.PackageDeleteCascade, actor)
	require.NoError(t, err)
	require.Len(t, current.Resources, 3)
	require.ErrorContains(t, biz.VerifyPackageDeleteConfirmation(f.dns.repo.Secrets, actor, *current, preview.Confirmation),
		biz.PackageDeleteReasonPreviewChanged)

	add(25, pkg, other.UserID, biz.PackageDeleteSite)
	_, err = adapted.Preview(ctx, pkg.ID, biz.PackageDeleteCascade, actor)
	require.ErrorContains(t, err, biz.PackageDeleteReasonReferenceUnavailable)
	exec(`CREATE TABLE cdn_stream_m510_unverified (id BIGINT NOT NULL)`)
	exec(`INSERT INTO cdn_stream_m510_unverified (id) VALUES (1)`)
	_, err = adapted.Preview(ctx, other.ID, biz.PackageDeleteCascade, actor)
	require.ErrorContains(t, err, biz.PackageDeleteReasonReferenceUnavailable)

	require.Equal(t, outboxCount, f.c.Outbox.Query().CountX(ctx))
	require.Equal(t, changesCount, f.c.ChangeOutbox.Query().CountX(ctx))
	readback := f.c.UserPackage.GetX(ctx, pkg.ID)
	require.Equal(t, pkg.Revision, readback.Revision)
	require.Equal(t, pkg.Status, readback.Status)
}
