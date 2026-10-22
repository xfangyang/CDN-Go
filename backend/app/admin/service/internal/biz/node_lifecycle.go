package biz

import (
	"fmt"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"slices"
)

const NodeLifecycleTask = "NODE_LIFECYCLE"

type NodeLifecycleAction string

const (
	NodeInitialize NodeLifecycleAction = "INITIALIZE"
	NodeEnable     NodeLifecycleAction = "ENABLE"
	NodeDisable    NodeLifecycleAction = "DISABLE"
	NodeDelete     NodeLifecycleAction = "DELETE"
	NodeReplace    NodeLifecycleAction = "REPLACE"
)

type NodeIPMapping struct {
	OldNodeIPID uint64 `json:"old_node_ip_id"`
	NewNodeIPID uint64 `json:"new_node_ip_id"`
}
type NodeLifecycleInput struct {
	NodeID, Revision, OldNodeID, OldRevision, AreaID uint64
	Type                                             string
	Action                                           NodeLifecycleAction
	IPMappings                                       []NodeIPMapping
}

// NodeLifecycleMember preserves membership settings; the adapter owns identity conflict checks. / U-045。
// NodeIPID zero denotes the primary IP, whose mapping is always primary to primary.
type NodeLifecycleMember struct {
	Source        string `json:"source"`
	ID            uint64 `json:"id"`
	NodeIPID      uint64 `json:"node_ip_id"`
	Address       string `json:"address"`
	LineID        uint64 `json:"line_id"`
	DNSLine       string `json:"dns_line"`
	Role          string `json:"role"`
	BackupDefault bool   `json:"backup_default"`
	Weight        uint32 `json:"weight"`
	Enabled       bool   `json:"enabled"`
	Revision      uint64 `json:"revision"`
}
type NodeLifecycleIP struct {
	ID      uint64
	Address string
}

func LifecycleError(reason string) error {
	code := 409
	if reason == "INVALID_REQUEST" || reason == "INVALID_MAPPING" {
		code = 400
	}
	if reason == "NOT_FOUND" {
		code = 404
	}
	if reason == "ADAPTER_UNAVAILABLE" || reason == "KEY_UNAVAILABLE" {
		code = 503
	}
	return kerrors.New(code, "NODE_LIFECYCLE_"+reason, "Node lifecycle action rejected")
}
func ValidateNodeLifecycleInput(in NodeLifecycleInput) error {
	if !ValidNodeID(in.NodeID) || !ValidNodeID(in.Revision) || !slices.Contains([]NodeLifecycleAction{NodeInitialize, NodeEnable, NodeDisable, NodeDelete, NodeReplace}, in.Action) {
		return LifecycleError("INVALID_REQUEST")
	}
	if in.Action == NodeInitialize || in.Action == NodeReplace {
		if !ValidNodeID(in.AreaID) || (in.Type != "L1" && in.Type != "L2") {
			return LifecycleError("INVALID_REQUEST")
		}
	} else if in.AreaID != 0 || in.Type != "" {
		return LifecycleError("INVALID_REQUEST")
	}
	if in.Action == NodeReplace {
		if !ValidNodeID(in.OldNodeID) || in.OldNodeID == in.NodeID || !ValidNodeID(in.OldRevision) {
			return LifecycleError("INVALID_REQUEST")
		}
	} else if in.OldNodeID != 0 || in.OldRevision != 0 || len(in.IPMappings) != 0 {
		return LifecycleError("INVALID_REQUEST")
	}
	return nil
}

// ReplacementIPMap enforces U-045 without moving or creating addresses. / 主 IP 恒为零到零。
func ReplacementIPMap(members []NodeLifecycleMember, oldIPs, newIPs []NodeLifecycleIP, mappings []NodeIPMapping) (map[uint64]uint64, error) {
	oldSet, newSet := map[uint64]bool{}, map[uint64]bool{}
	for _, ip := range oldIPs {
		oldSet[ip.ID] = true
	}
	for _, ip := range newIPs {
		newSet[ip.ID] = true
	}
	result, used := map[uint64]uint64{0: 0}, map[uint64]bool{}
	for _, m := range mappings {
		if m.OldNodeIPID == 0 || m.NewNodeIPID == 0 || !oldSet[m.OldNodeIPID] || !newSet[m.NewNodeIPID] || used[m.NewNodeIPID] {
			return nil, LifecycleError("INVALID_MAPPING")
		}
		if _, ok := result[m.OldNodeIPID]; ok {
			return nil, LifecycleError("INVALID_MAPPING")
		}
		result[m.OldNodeIPID] = m.NewNodeIPID
		used[m.NewNodeIPID] = true
	}
	for _, m := range members {
		if _, ok := result[m.NodeIPID]; !ok {
			return nil, LifecycleError("MAPPING_REQUIRED")
		}
	}
	return result, nil
}
func NodeLifecycleEventKey(id, attempt uint64) string {
	return fmt.Sprintf("node-lifecycle:%d:%d", id, attempt)
}

// ReplacedMembers updates only IP identity and address; member configuration remains unchanged.
func ReplacedMembers(members []NodeLifecycleMember, mainIP string, newIPs []NodeLifecycleIP, mapping map[uint64]uint64) ([]NodeLifecycleMember, error) {
	addresses := map[uint64]string{0: mainIP}
	for _, ip := range newIPs {
		addresses[ip.ID] = ip.Address
	}
	result := slices.Clone(members)
	for i := range result {
		target, ok := mapping[result[i].NodeIPID]
		if !ok {
			return nil, LifecycleError("MAPPING_REQUIRED")
		}
		address, ok := addresses[target]
		if !ok || address == "" {
			return nil, LifecycleError("INVALID_MAPPING")
		}
		result[i].NodeIPID = target
		result[i].Address = address
	}
	return result, nil
}
