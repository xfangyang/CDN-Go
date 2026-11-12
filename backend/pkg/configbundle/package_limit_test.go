package configbundle

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// R-PKG-11: only a positive HTTP package cap requires the new capability.
func TestM507PackageLimitCapabilityAndWireCompatibility(t *testing.T) {
	legacy := testBundle()
	wire, err := Encode(legacy)
	require.NoError(t, err)
	decoded, err := Decode(wire)
	require.NoError(t, err)
	require.Empty(t, RequiredCapabilities(decoded))
	require.NoError(t, CheckCapabilities(decoded.SchemaVersion, RequiredCapabilities(decoded), nil, []uint32{1}))

	bundle, site := l2TestBundle(), l2TestSite()
	oldV2 := marshalTest(t, site)
	require.NotContains(t, string(oldV2), "package_connection_limit")
	bundle.Sites = []json.RawMessage{oldV2}
	wire, err = Encode(bundle)
	require.NoError(t, err)
	decoded, err = Decode(wire)
	require.NoError(t, err)
	require.Equal(t, oldV2, decoded.Sites[0])
	require.Equal(t, []string{L2Capability}, RequiredCapabilities(decoded))
	require.NoError(t, CheckCapabilities(decoded.SchemaVersion, RequiredCapabilities(decoded), []string{L2Capability}, []uint32{1, 2}))

	// Explicit zero is accepted as input and canonicalized to the original wire shape.
	bundle.Sites[0] = bytes.Replace(oldV2, []byte(`"origin":`), []byte(`"package_connection_limit":0,"origin":`), 1)
	zeroWire, err := Encode(bundle)
	require.NoError(t, err)
	require.Equal(t, wire, zeroWire)

	site.PackageConnectionLimit = 3
	bundle.Sites[0] = marshalTest(t, site)
	wire, err = Encode(bundle)
	require.NoError(t, err)
	decoded, err = Decode(wire)
	require.NoError(t, err)
	parsed, err := ParseV2Site(decoded.Sites[0])
	require.NoError(t, err)
	require.EqualValues(t, 3, parsed.PackageConnectionLimit)
	required := RequiredCapabilities(decoded)
	require.Equal(t, []string{L2Capability, PackageConnectionLimitCapability}, required)
	require.ErrorIs(t, CheckCapabilities(decoded.SchemaVersion, required, []string{L2Capability}, []uint32{1, 2}), ErrCapability)
	require.NoError(t, CheckCapabilities(decoded.SchemaVersion, required, required, []uint32{1, 2}))
}

// R-PKG-11: every site in a sold package carries the same node-local cap.
func TestM507PackageLimitValidation(t *testing.T) {
	bundle, first, second := l2TestBundle(), l2TestSite(), l2TestSite()
	first.PackageConnectionLimit, second.PackageConnectionLimit = 3, 3
	second.ID, second.Hosts = "8", []string{"other.test.invalid"}
	bundle.Sites = []json.RawMessage{marshalTest(t, first), marshalTest(t, second)}
	require.NoError(t, bundle.Validate())
	for _, different := range []uint32{0, 4} {
		second.PackageConnectionLimit = different
		bundle.Sites[1] = marshalTest(t, second)
		require.ErrorIs(t, bundle.Validate(), ErrInvalid)
	}
	second.UserPackageID = "3"
	bundle.Sites[1] = marshalTest(t, second)
	require.NoError(t, bundle.Validate())
	for _, value := range []string{`null`, `-1`, `1.5`, `4294967296`, `"3"`, `true`} {
		raw := bytes.Replace(bundle.Sites[0], []byte(`"package_connection_limit":3`), []byte(`"package_connection_limit":`+value), 1)
		_, err := ParseV2Site(raw)
		require.ErrorIs(t, err, ErrInvalid, value)
	}
	base := marshalTest(t, first.SitePolicy)
	_, err := ParseSite(bytes.Replace(base, []byte(`"id":`), []byte(`"package_connection_limit":1,"id":`), 1))
	require.ErrorIs(t, err, ErrInvalid)
}
