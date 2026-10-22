package biz

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestM307LifecycleInputAndU045Mappings(t *testing.T) {
	valid := NodeLifecycleInput{NodeID: 1, Revision: 1, Action: NodeInitialize, AreaID: 1, Type: "L1"}
	require.NoError(t, ValidateNodeLifecycleInput(valid))
	for _, action := range []NodeLifecycleAction{NodeEnable, NodeDisable, NodeDelete} {
		require.NoError(t, ValidateNodeLifecycleInput(NodeLifecycleInput{NodeID: 1, Revision: 1, Action: action}))
	}
	replace := NodeLifecycleInput{NodeID: 2, Revision: 1, OldNodeID: 1, OldRevision: 1, AreaID: 1, Type: "L2", Action: NodeReplace}
	require.NoError(t, ValidateNodeLifecycleInput(replace))
	for _, edit := range []func(*NodeLifecycleInput){func(i *NodeLifecycleInput) { i.NodeID = 0 }, func(i *NodeLifecycleInput) { i.Revision = 0 }, func(i *NodeLifecycleInput) { i.Action = "UNKNOWN" }, func(i *NodeLifecycleInput) { i.AreaID = 0 }, func(i *NodeLifecycleInput) { i.Type = "X" }, func(i *NodeLifecycleInput) { i.OldNodeID = 1 }, func(i *NodeLifecycleInput) { i.IPMappings = []NodeIPMapping{{1, 2}} }} {
		copy := valid
		edit(&copy)
		require.Error(t, ValidateNodeLifecycleInput(copy))
	}
	for _, edit := range []func(*NodeLifecycleInput){func(i *NodeLifecycleInput) { i.OldNodeID = 0 }, func(i *NodeLifecycleInput) { i.OldRevision = 0 }, func(i *NodeLifecycleInput) { i.OldNodeID = i.NodeID }} {
		copy := replace
		edit(&copy)
		require.Error(t, ValidateNodeLifecycleInput(copy))
	}
	require.Error(t, ValidateNodeLifecycleInput(NodeLifecycleInput{NodeID: 1, Revision: 1, Action: NodeEnable, Type: "L1"}))
	oldIPs := []NodeLifecycleIP{{ID: 3, Address: "192.0.2.3"}, {ID: 4, Address: "192.0.2.4"}}
	newIPs := []NodeLifecycleIP{{ID: 5, Address: "192.0.2.5"}, {ID: 6, Address: "192.0.2.6"}}
	members := []NodeLifecycleMember{{ID: 10, NodeIPID: 0}, {ID: 11, NodeIPID: 3}, {ID: 12, NodeIPID: 3, DNSLine: "other"}}
	got, e := ReplacementIPMap(members, oldIPs, newIPs, []NodeIPMapping{{3, 5}})
	require.NoError(t, e)
	require.Equal(t, map[uint64]uint64{0: 0, 3: 5}, got)
	// U-045: cross-line reuse of the same old IP reuses exactly one mapping; missing/many-to-one/cross-owner/primary mapping reject the entire operation.
	for _, mapping := range [][]NodeIPMapping{nil, {{3, 5}, {4, 5}}, {{3, 5}, {3, 6}}, {{3, 9}}, {{9, 5}}, {{0, 5}}, {{3, 0}}} {
		_, e = ReplacementIPMap(members, oldIPs, newIPs, mapping)
		require.Error(t, e)
	}
	require.Equal(t, "node-lifecycle:2:3", NodeLifecycleEventKey(2, 3))
	for _, code := range []string{"INVALID_REQUEST", "INVALID_MAPPING", "NOT_FOUND", "ADAPTER_UNAVAILABLE", "KEY_UNAVAILABLE", "BUSY"} {
		require.Error(t, LifecycleError(code))
	}
	preserved := []NodeLifecycleMember{{ID: 2, NodeIPID: 3, Role: "BACKUP", Weight: 9, BackupDefault: true, Enabled: true}, {ID: 3, NodeIPID: 0}}
	mapped, e := ReplacedMembers(preserved, "192.0.2.9", newIPs, map[uint64]uint64{0: 0, 3: 5})
	require.NoError(t, e)
	require.Equal(t, "192.0.2.5", mapped[0].Address)
	require.Equal(t, uint64(5), mapped[0].NodeIPID)
	require.Equal(t, "BACKUP", mapped[0].Role)
	require.Equal(t, uint32(9), mapped[0].Weight)
	require.True(t, mapped[0].BackupDefault)
	require.True(t, mapped[0].Enabled)
	require.Equal(t, "192.0.2.9", mapped[1].Address)
	require.Equal(t, uint64(3), preserved[0].NodeIPID, "original saved snapshot is unchanged")
	_, e = ReplacedMembers(preserved, "192.0.2.9", newIPs, map[uint64]uint64{0: 0})
	require.Error(t, e)
	_, e = ReplacedMembers(preserved, "192.0.2.9", newIPs, map[uint64]uint64{0: 0, 3: 99})
	require.Error(t, e)

}
