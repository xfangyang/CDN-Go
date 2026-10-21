package biz

import "slices"

type ConfigTargets struct {
	LineID             uint64
	BackupLineIDs      []uint64
	OldLineIDs         []uint64
	PackageChangePhase string
	L2Enabled          bool
}

// SelectConfigNodes consumes a consistent topology supplied by the owning real domain.
// R-CFG-02/R-PKG-20: offline nodes remain targets; online is never a selection filter.
func SelectConfigNodes(in ConfigTargets, lineMembers map[uint64][]uint64, l2Nodes []uint64) ([]uint64, error) {
	lines := append([]uint64{in.LineID}, in.BackupLineIDs...)
	switch in.PackageChangePhase {
	case "PUBLISHING", "SWITCHING_DNS", "DRAINING":
		lines = append(lines, in.OldLineIDs...)
	case "", "COMPLETED":
	default:
		return nil, ConfigError("INVALID_TARGETS")
	}
	ids := []uint64{}
	for _, line := range lines {
		if !ValidNodeID(line) {
			return nil, ConfigError("INVALID_TARGETS")
		}
		members, ok := lineMembers[line]
		if !ok {
			return nil, ConfigError("INVALID_TARGETS")
		}
		ids = append(ids, members...)
	}
	if in.L2Enabled {
		ids = append(ids, l2Nodes...)
	}
	for _, id := range ids {
		if !ValidNodeID(id) {
			return nil, ConfigError("INVALID_TARGETS")
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}
