package biz

import "slices"

type PublishTarget struct {
	NodeID        uint64
	Status, Error string
}
type PublishSummary struct {
	Status string
	Failed []PublishTarget
}

// AggregatePublication is also the future site publication contract. / R-CFG-04。
func AggregatePublication(targets []PublishTarget) (PublishSummary, error) {
	result := PublishSummary{Status: "SAVED", Failed: []PublishTarget{}}
	if len(targets) == 0 {
		return result, nil
	}
	result.Status = "SYNCED"
	for _, t := range targets {
		if !ValidNodeID(t.NodeID) || !slices.Contains([]string{"SAVED", "PENDING", "APPLYING", "SYNCED", "FAILED"}, t.Status) {
			return result, ConfigError("INVALID_STATE")
		}
		if t.Status == "FAILED" {
			result.Failed = append(result.Failed, t)
		} else if t.Status != "SYNCED" {
			result.Status = "PENDING"
		}
	}
	if len(result.Failed) > 0 {
		result.Status = "FAILED"
	}
	return result, nil
}

// RetainedConfigVersions is a window plus pins, never a hard cap. / U-041。
func RetainedConfigVersions(versions []uint64, window int, protected ...uint64) map[uint64]bool {
	sorted := slices.Clone(versions)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	slices.Reverse(sorted)
	keep := map[uint64]bool{}
	for _, v := range sorted[:min(max(window, 0), len(sorted))] {
		keep[v] = true
	}
	for _, v := range protected {
		if v != 0 {
			keep[v] = true
		}
	}
	return keep
}
