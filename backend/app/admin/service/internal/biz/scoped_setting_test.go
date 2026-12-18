package biz

import (
	"cdn-go/pkg/configvalue"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"testing"
)

// R-CFG-01 / U-047 / U-048: scopes, legacy aliases and errors are explicit.
func TestM309ScopedContracts(t *testing.T) {
	for _, category := range []string{"NGINX", "ERROR_PAGE", "RESOURCE"} {
		for _, scope := range []string{"GLOBAL", "AREA", "NODE"} {
			id := uint64(1)
			if scope == "GLOBAL" {
				id = 0
			}
			e := ValidateSettingScope(category, scope, id)
			if category == "RESOURCE" && scope == "NODE" {
				require.Error(t, e)
			} else {
				require.NoError(t, e)
			}
		}
		v, _, e := ResolveScoped(category)
		require.NoError(t, e)
		require.NotEmpty(t, v)
	}
	for _, v := range []struct {
		category, scope string
		id              uint64
	}{{"BAD", "GLOBAL", 0}, {"NGINX", "GLOBAL", 1}, {"NGINX", "AREA", 0}, {"NGINX", "NODE", 0}, {"NGINX", "BAD", 1}} {
		require.Error(t, ValidateSettingScope(v.category, v.scope, v.id))
	}
	_, _, e := ResolveScoped("BAD")
	require.Error(t, e)
	_, _, e = ResolveScoped("NGINX", map[string]json.RawMessage{"proxy_connect_timeout": configvalue.Raw(76)})
	require.Error(t, e)
	_, e = LegacyNodeOverrides(nil, nil, trans.Ptr(uint64(0)))
	require.Error(t, e)
	_, e = LegacyNodeOverrides(trans.Ptr("/"), nil, nil)
	require.Error(t, e)
	v, e := LegacyNodeOverrides(trans.Ptr(""), nil, nil)
	require.NoError(t, e)
	require.Empty(t, v)
	fields, e := ScopedSchema("ERROR_PAGE")
	require.NoError(t, e)
	require.Error(t, fields[0].Check([]byte{'"', 255, '"'}))
	require.NoError(t, fields[0].Check(configvalue.Raw("")))
}

// M7-10 / §9.14 / R-CFG-01: 全局 WAF 配置 is a scoped category with the recommended defaults; a lower
// layer overrides a field, and a value outside its range is refused.
func TestM710ScopedWAFSetting(t *testing.T) {
	effective, origins, err := ResolveScoped("FIREWALL_WAF", map[string]json.RawMessage{"limits": json.RawMessage(`{"json_depth":32}`)})
	if err != nil {
		t.Fatal(err)
	}
	var limits map[string]int
	if err = json.Unmarshal(effective["limits"], &limits); err != nil {
		t.Fatal(err)
	}
	if limits["json_depth"] != 32 || limits["scan_bytes"] != 16777216 || len(limits) != 10 || string(effective["enabled"]) != "true" {
		t.Fatalf("effective %v", effective)
	}
	if origins["limits.json_depth"] != 0 || origins["limits.scan_bytes"] != -1 {
		t.Fatalf("origins %v", origins)
	}
	if err = ValidateSettingScope("FIREWALL_WAF", "NODE", 5); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"limits":{"json_depth":0}}`, `{"limits":{"nope":1}}`, `{"enabled":"yes"}`} {
		if _, _, err = ResolveScoped("FIREWALL_WAF", map[string]json.RawMessage{"x": json.RawMessage(bad)}); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
}
