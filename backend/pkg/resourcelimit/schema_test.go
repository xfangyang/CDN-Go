package resourcelimit

import (
	"cdn-go/pkg/configvalue"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"math"
	"testing"
	"time"
)

// U-047 / M3-09: defaults, ordinary overriding, strict shared caps, ports and future consumer contracts.
func TestM309ResourceRules(t *testing.T) {
	for _, f := range Fields {
		require.NoError(t, f.Check(f.Default), f.Path)
		require.Error(t, f.Check([]byte("null")))
		if f.Kind == "integer" {
			require.NoError(t, f.Check(configvalue.Raw(f.Min)))
			require.NoError(t, f.Check(configvalue.Raw(f.Max)))
			require.Error(t, f.Check(configvalue.Raw(f.Max+1)))
		}
	}
	obj := func(s string) map[string]json.RawMessage {
		v, e := configvalue.Object([]byte(s))
		require.NoError(t, e)
		return v
	}
	values, sources, e := Resolve(obj(`{"site":{"daily_log_downloads":1,"related":{"dns_api":{"minimum":1}}}}`), obj(`{"site":{"daily_log_downloads":5,"related":{"dns_api":{"multiplier":0}}},"common":{"allowed_ports":["100-102",103,101]},"stream":{"forbidden_ports":[101]}}`))
	require.NoError(t, e)
	require.Equal(t, 1, sources["site.daily_log_downloads"])
	flat, e := Fields.Flatten(values)
	require.NoError(t, e)
	require.Equal(t, "5", string(flat["site.daily_log_downloads"]))
	require.JSONEq(t, `["100-103"]`, string(flat["common.allowed_ports"]))
	ok, e := PortAllowed(101, false, values)
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = PortAllowed(101, true, values)
	require.NoError(t, e)
	require.False(t, ok)
	empty, _, e := Resolve(obj(`{"common":{"allowed_ports":[]}}`))
	require.NoError(t, e)
	ok, e = PortAllowed(80, false, empty)
	require.NoError(t, e)
	require.False(t, ok)
	forbidden, _, e := Resolve(obj(`{"common":{"forbidden_ports":[80]}}`))
	require.NoError(t, e)
	ok, e = PortAllowed(80, false, forbidden)
	require.NoError(t, e)
	require.False(t, ok)
	for _, raw := range []string{`[0]`, `[65536]`, `["2-1"]`, `["1-2;xx"]`, `[false]`, `null`, `["01-3"]`} {
		_, e := Ranges([]byte(raw))
		require.Error(t, e)
	}
	for _, raw := range []string{`[]`, `[80,80]`, `[0]`, `["80"]`} {
		require.Error(t, portsCheck([]byte(raw)))
	}
	for _, v := range []struct{ min, mul, base, want uint64 }{{10, 2, 1, 10}, {10, 2, 10, 20}, {0, 0, 100, 0}} {
		got, e := RelatedCap(v.min, v.mul, v.base)
		require.NoError(t, e)
		require.Equal(t, v.want, got)
	}
	_, e = RelatedCap(0, 2, math.MaxUint64)
	require.Error(t, e)
	require.Equal(t, uint64(10), SharedCap(10))
	require.Equal(t, uint64(20), SharedCap(10, 20, 30))
	require.Equal(t, uint64(0), SharedCap(10, 20, 0))
	at := time.Date(2026, 10, 23, 1, 0, 0, 0, time.FixedZone("test", 8*3600))
	require.Equal(t, "1:refresh:2026-10-22", DayKey(1, "refresh", at))
	require.Equal(t, 2, UniqueTargets([]string{"a", "a", "b"}))
	n, e := UniqueIPs([]string{"192.0.2.1", "::ffff:192.0.2.1"})
	require.NoError(t, e)
	require.Equal(t, 1, n)
	_, e = UniqueIPs([]string{"bad"})
	require.Error(t, e)
	deadline, e := RetentionDeadline(at, 24)
	require.NoError(t, e)
	require.Equal(t, at.Add(24*time.Hour), deadline)
	_, e = RetentionDeadline(at, 0)
	require.Error(t, e)
}
