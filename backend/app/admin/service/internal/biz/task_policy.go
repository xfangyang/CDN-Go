package biz

import "time"

func TaskTerminal(status string) bool {
	return status == "SUCCEEDED" || status == "FAILED" || status == "CANCELLED"
}
func TaskDeadlineReached(now time.Time, first *time.Time) bool {
	return first != nil && !now.Before(first.Add(24*time.Hour))
}

// ValidateTaskGraph rejects missing dependencies and cycles, including an existing corrupt graph.
func ValidateTaskGraph(id uint64, deps []uint64, graph map[uint64][]uint64) error {
	graph[id] = deps
	visiting, done := map[uint64]bool{}, map[uint64]bool{}
	var visit func(uint64) error
	visit = func(n uint64) error {
		if visiting[n] {
			return CustomerError("TASK_DEPENDENCY_CYCLE")
		}
		if done[n] {
			return nil
		}
		links, ok := graph[n]
		if !ok || n == 0 {
			return CustomerError("TASK_DEPENDENCY_NOT_FOUND")
		}
		visiting[n] = true
		seen := map[uint64]bool{}
		for _, d := range links {
			if seen[d] {
				return CustomerError("TASK_DEPENDENCY_DUPLICATE")
			}
			seen[d] = true
			if err := visit(d); err != nil {
				return err
			}
		}
		visiting[n] = false
		done[n] = true
		return nil
	}
	return visit(id)
}

func TaskDependencies(states []string) (ready bool, reason string) {
	ready = true
	for _, state := range states {
		if state == "FAILED" || state == "CANCELLED" {
			return false, "TASK_DEPENDENCY_UNSUCCESSFUL"
		}
		if state != "SUCCEEDED" {
			ready = false
		}
	}
	return ready, ""
}
