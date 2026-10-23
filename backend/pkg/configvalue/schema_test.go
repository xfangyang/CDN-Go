package configvalue

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// R-CFG-01: JSON objects are strict and patching never mutates its caller.
func TestM309Objects(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{"a":1,"a":2}`, `{"a":}`, `{} {}`, `{"a":1`} {
		_, e := Object([]byte(raw))
		require.Error(t, e)
	}
	s := Schema{{Path: "group.enabled", Kind: "boolean", Default: Raw(true)}}
	a, e := Object([]byte(`{"group":{"enabled":false}}`))
	require.NoError(t, e)
	v, src, e := s.Resolve(a)
	require.NoError(t, e)
	require.Equal(t, 0, src["group.enabled"])
	require.JSONEq(t, `{"enabled":false}`, string(v["group"]))
	_, e = s.Patch(a, nil, []string{"group.enabled"})
	require.NoError(t, e)
	require.JSONEq(t, `{"enabled":false}`, string(a["group"]))
	for _, raw := range []string{`{"bad":1}`, `{"group":null}`, `{"group":{"enabled":null}}`, `{"group":{"enabled":true,"enabled":false}}`} {
		v, e := Object([]byte(raw))
		require.NoError(t, e)
		_, e = s.Flatten(v)
		require.Error(t, e)
	}
}
