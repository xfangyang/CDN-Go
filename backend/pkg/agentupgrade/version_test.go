package agentupgrade

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

// U-046: compare precedence, not lexicographic labels or the master version.
func TestM308StrictVersionAdmission(t *testing.T) {
	ordered := []string{"1.9.0-alpha", "1.9.0-alpha.1", "1.9.0-alpha.beta", "1.9.0-beta", "1.9.0-beta.2", "1.9.0-beta.11", "1.9.0-rc.1", "1.9.0", "1.10.0", "99999999999999999999999999999999.0.0"}
	for i, a := range ordered {
		for k, b := range ordered {
			c, e := Compare(a, b)
			require.NoError(t, e)
			switch {
			case i < k:
				require.Negative(t, c)
			case i > k:
				require.Positive(t, c)
			default:
				require.Zero(t, c)
			}
		}
	}
	for _, s := range []string{"dev", "v1.2.3", "1", "1.2", "01.2.3", "1.02.3", "1.2.03", "1.2.3-01", "1.2.3-", "1.2.3+", "1.2.3-a..b", "1.2.3 a", strings.Repeat("1", 129) + ".0.0"} {
		_, e := Compare(s, "1.0.0")
		require.Error(t, e, s)
	}
	c, e := Compare("1.9.0+source", "1.9.0+target")
	require.NoError(t, e)
	require.Zero(t, c)
	require.NoError(t, Eligible("1.9.0", "1.10.0", "1.9.0"))
	for _, p := range [][3]string{{"1.8.0", "1.10.0", "1.9.0"}, {"1.10.0", "1.10.0", "1.9.0"}, {"1.11.0", "1.10.0", "1.9.0"}, {"1.10.0+a", "1.10.0+b", "1.9.0"}, {"dev", "1.10.0", "1.9.0"}} {
		require.Error(t, Eligible(p[0], p[1], p[2]))
	}
}

// R-NODE-07: ceiling uses the original total, independent of remaining/online targets.
func TestM308BatchAndBoundContract(t *testing.T) {
	for n, want := range map[int]int{1: 1, 2: 1, 5: 1, 6: 2, 100: 20, 101: 20} {
		require.Equal(t, want, BatchSize(n))
	}
	p := Payload{BatchID: 1, TargetID: 2, Source: "1.9.0", Version: "1.10.0", Minimum: "1.9.0", ManifestSHA256: strings.Repeat("a", 64), Name: "TEST-ONLY-agent", SHA256: strings.Repeat("b", 64), Size: 1}
	raw, e := json.Marshal(p)
	require.NoError(t, e)
	got, e := Decode(raw)
	require.NoError(t, e)
	require.Equal(t, p, got)
	_, e = Decode(append(raw, []byte("{}")...))
	require.Error(t, e)
	_, e = Decode([]byte(strings.Replace(string(raw), "\"size\":1", "\"unknown\":1,\"size\":1", 1)))
	require.Error(t, e)
	for _, mutate := range []func(*Payload){func(p *Payload) { p.BatchID = 0 }, func(p *Payload) { p.TargetID = 0 }, func(p *Payload) { p.Source = "dev" }, func(p *Payload) { p.Name = "../agent" }, func(p *Payload) { p.SHA256 = "bad" }, func(p *Payload) { p.Size = 0 }} {
		bad := p
		mutate(&bad)
		require.Error(t, bad.Validate())
	}
}
