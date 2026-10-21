package configbundle

import (
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func testBundle() Bundle {
	return Empty(Node{ID: "9007199254740993", AreaID: "2", Type: "L1", Name: "TEST ONLY node", IPs: []string{"192.0.2.1", "10.0.0.2"}}, Keys{Day: "2026-10-21", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))})
}
func TestM303DeterministicWireDigestsAndBoundSignatures(t *testing.T) {
	b := testBundle()
	wire, e := Encode(b)
	require.NoError(t, e)
	again, e := Encode(b)
	require.NoError(t, e)
	require.Equal(t, wire, again)
	decoded, e := Decode(wire)
	require.NoError(t, e)
	require.Len(t, decoded.Digests, 12)
	require.Equal(t, b.Node, decoded.Node)
	public, private, e := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, e)
	m := Metadata{NodeID: 9007199254740993, Version: 17, Schema: 1, SHA256: SHA256(wire), Size: int64(len(wire))}
	m.Signature, e = Sign(private, m)
	require.NoError(t, e)
	require.NoError(t, Verify(public, m, wire))
	for _, alter := range []func(*Metadata){func(m *Metadata) { m.NodeID++ }, func(m *Metadata) { m.Version++ }, func(m *Metadata) { m.Schema++ }, func(m *Metadata) { m.Size++ }, func(m *Metadata) { m.SHA256 = SHA256([]byte("TEST ONLY changed")) }, func(m *Metadata) { m.Signature = "invalid" }} {
		changed := m
		alter(&changed)
		require.Error(t, Verify(public, changed, wire))
	}
	wire[0] ^= 1
	require.Error(t, Verify(public, m, wire))
	_, e = Decode(wire)
	require.Error(t, e)
	_, e = Sign(nil, m)
	require.Error(t, e)
	_, e = Sign(private, Metadata{})
	require.Error(t, e)
	require.False(t, ValidSHA("ABC"))
	require.True(t, ValidSHA(m.SHA256))
}
func TestM303StrictEnvelopeAndUnavailableDomains_U037_U034(t *testing.T) {
	for _, alter := range []func(*Bundle){func(b *Bundle) { b.Node.ID = "01" }, func(b *Bundle) { b.Node.Type = "UNKNOWN" }, func(b *Bundle) { b.Node.IPs = append(b.Node.IPs, b.Node.IPs[0]) }, func(b *Bundle) { b.Node.IPs = []string{"127.0.0.1"} }, func(b *Bundle) { b.Keys.Current = "" }, func(b *Bundle) { b.Keys.Previous = "TEST ONLY invalid" }, func(b *Bundle) { b.Keys.Day = "invalid" }, func(b *Bundle) { b.SchemaVersion = 2 }, func(b *Bundle) { b.Nginx = map[string]json.RawMessage{"workers": json.RawMessage(`1`)} }, func(b *Bundle) { b.Sites = []json.RawMessage{json.RawMessage(`{}`)} }} {
		b := testBundle()
		alter(&b)
		_, e := Encode(b)
		require.Error(t, e)
	}
	wire, e := Encode(testBundle())
	require.NoError(t, e)
	b, e := Decode(wire)
	require.NoError(t, e)
	compress := func(raw []byte) []byte {
		var out bytes.Buffer
		w := gzip.NewWriter(&out)
		_, e := w.Write(raw)
		require.NoError(t, e)
		require.NoError(t, w.Close())
		return out.Bytes()
	}
	raw, e := json.Marshal(b)
	require.NoError(t, e)
	for _, changed := range [][]byte{append([]byte(" "), raw...), bytes.Replace(raw, []byte(`"schema_version":1`), []byte(`"schema_version":1,"schema_version":1`), 1), bytes.Replace(raw, []byte(`"schema_version":1`), []byte(`"unknown":1,"schema_version":1`), 1), bytes.Replace(raw, []byte(`"sites":[]`), []byte(`"sites":null`), 1), bytes.Replace(raw, []byte(`TEST ONLY node`), []byte(`TEST ONLY tampered`), 1)} {
		_, e = Decode(compress(changed))
		require.Error(t, e)
	}
	_, e = Decode(append(wire, wire...))
	require.Error(t, e)
	_, e = Decode(nil)
	require.Error(t, e)
	// R-CC-07: schema and every capability are checked, with no ignored feature.
	require.NoError(t, CheckCapabilities(1, []string{"tls.fingerprint"}, []string{"tls.fingerprint"}, []uint32{1}))
	require.Error(t, CheckCapabilities(1, []string{"tls.fingerprint"}, nil, []uint32{1}))
	require.Error(t, CheckCapabilities(1, nil, nil, []uint32{2}))
	require.Error(t, CheckCapabilities(1, []string{""}, nil, []uint32{1}))
}
