package biz

import (
	"slices"
	"testing"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

func m510Preview() PackageDeletePreview {
	return PackageDeletePreview{
		ID: 42, UserID: 7, Revision: 5, Mode: PackageDeleteCascade,
		Name: "TEST ONLY sold package", CNAME: "m510.package.test.invalid",
		Resources: []PackageDeleteReference{
			{Kind: PackageDeleteStream, ID: 31, UserID: 7, PackageID: 42, Revision: 2, Name: "TEST ONLY TCP"},
			{Kind: PackageDeleteSite, ID: 11, UserID: 7, PackageID: 42, Revision: 3, Name: "m510.site.test.invalid"},
		},
	}
}

// R-PKG-13: changing the package or resource scope invalidates confirmation.
func TestM510PackageDeleteConfirmationBindsActualScope(t *testing.T) {
	keys := m506QuoteKeyring(t)
	const actor = uint32(8)
	scope := m510Preview()
	preview, err := IssuePackageDeletePreview(keys, actor, scope)
	require.NoError(t, err)
	require.True(t, preview.Allowed)
	require.NotEmpty(t, preview.Confirmation)
	require.Equal(t, PackageDeleteSite, preview.Resources[0].Kind)
	require.Equal(t, PackageDeleteStream, scope.Resources[0].Kind, "canonicalization leaves the original snapshot unchanged")
	require.NoError(t, VerifyPackageDeleteConfirmation(keys, actor, scope, preview.Confirmation))

	for _, change := range []struct {
		name  string
		apply func(*PackageDeletePreview)
	}{
		{"package revision", func(p *PackageDeletePreview) { p.Revision++ }},
		{"CNAME", func(p *PackageDeletePreview) { p.CNAME = "m510.other.test.invalid" }},
		{"site revision", func(p *PackageDeletePreview) { p.Resources[1].Revision++ }},
		{"resource identity", func(p *PackageDeletePreview) { p.Resources[0].ID++ }},
		{"removed reference", func(p *PackageDeletePreview) { p.Resources = p.Resources[1:] }},
		{"added reference", func(p *PackageDeletePreview) {
			ref := p.Resources[0]
			ref.ID++
			p.Resources = append(p.Resources, ref)
		}},
	} {
		t.Run(change.name, func(t *testing.T) {
			current := scope
			current.Resources = slices.Clone(scope.Resources)
			change.apply(&current)
			err := VerifyPackageDeleteConfirmation(keys, actor, current, preview.Confirmation)
			require.Equal(t, PackageDeleteReasonPreviewChanged, kerrors.Reason(err))
		})
	}

	err = VerifyPackageDeleteConfirmation(keys, actor+1, scope, preview.Confirmation)
	require.Equal(t, PackageDeleteReasonConfirmationInvalid, kerrors.Reason(err))
	for _, changed := range []string{"id", "owner"} {
		other := scope
		other.Resources = slices.Clone(scope.Resources)
		if changed == "id" {
			other.ID++
		} else {
			other.UserID++
		}
		for i := range other.Resources {
			other.Resources[i].PackageID = other.ID
			other.Resources[i].UserID = other.UserID
		}
		err = VerifyPackageDeleteConfirmation(keys, actor, other, preview.Confirmation)
		require.Equal(t, PackageDeleteReasonConfirmationInvalid, kerrors.Reason(err))
	}

	scope.Resources = nil
	emptyCascade, err := IssuePackageDeletePreview(keys, actor, scope)
	require.NoError(t, err)
	scope.Mode = PackageDeleteOnly
	err = VerifyPackageDeleteConfirmation(keys, actor, scope, emptyCascade.Confirmation)
	require.Equal(t, PackageDeleteReasonConfirmationInvalid, kerrors.Reason(err))
	require.NoError(t, VerifyPackageDeleteConfirmation(keys, actor, scope, ""))
	scope.Mode = PackageDeleteCascade
	err = VerifyPackageDeleteConfirmation(keys, actor, scope, "")
	require.Equal(t, PackageDeleteReasonConfirmationRequired, kerrors.Reason(err))
}

// R-PKG-13 / U-037: verified references block package-only removal; ambiguous
// ownership or identity cannot produce a confirmation for either operation.
func TestM510PackageDeleteUnverifiedReferencesFailClosed(t *testing.T) {
	keys := m506QuoteKeyring(t)
	scope := m510Preview()
	scope.Mode = PackageDeleteOnly
	preview, err := IssuePackageDeletePreview(keys, 8, scope)
	require.NoError(t, err)
	require.False(t, preview.Allowed)
	require.Equal(t, PackageDeleteReasonReferences, preview.Reason)
	require.Empty(t, preview.Confirmation)
	require.Len(t, preview.Resources, 2)

	for _, mode := range []PackageDeleteMode{PackageDeleteOnly, PackageDeleteCascade} {
		for _, invalidate := range []func(*PackageDeletePreview){
			func(p *PackageDeletePreview) { p.Resources[0].UserID++ },
			func(p *PackageDeletePreview) { p.Resources[0].PackageID++ },
			func(p *PackageDeletePreview) { p.Resources[0].Revision = 0 },
			func(p *PackageDeletePreview) { p.Resources[0].Kind = "UNKNOWN" },
			func(p *PackageDeletePreview) { p.Resources = append(p.Resources, p.Resources[0]) },
		} {
			current := m510Preview()
			current.Mode = mode
			invalidate(&current)
			preview, err := IssuePackageDeletePreview(keys, 8, current)
			require.Nil(t, preview)
			require.Equal(t, PackageDeleteReasonReferenceUnavailable, kerrors.Reason(err))
		}
	}
}
