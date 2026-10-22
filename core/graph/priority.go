package graph

import (
	"cmp"
	"slices"
	"time"
)

// ChainLengths expects a validated DAG and counts unfinished descendants along
// the longest path, excluding the task itself. Keys are goal/task identities.
func ChainLengths(tasks []Task, edges []Edge) map[string]int {
	live := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		live[task.GoalID+"/"+task.ID] = !controlTaskEnded(task)
	}
	after := make(map[string][]string)
	for _, edge := range edges {
		from, to := edge.SourceGoal()+"/"+edge.From, edge.GoalID+"/"+edge.To
		if live[from] && live[to] {
			after[from] = append(after[from], to)
		}
	}
	lengths := make(map[string]int, len(tasks))
	var visit func(string) int
	visit = func(key string) int {
		if length, seen := lengths[key]; seen {
			return length
		}
		length := 0
		for _, next := range after[key] {
			length = max(length, 1+visit(next))
		}
		lengths[key] = length
		return length
	}
	for key, unfinished := range live {
		if unfinished {
			visit(key)
		}
	}
	return lengths
}

// PriorityGroups keeps every Goal's full unfinished prerequisite closure even
// when a shared member receives a higher rank from another Goal. Task ranks use
// goal/task keys; group members follow input order and do not alias touches.
func PriorityGroups(tasks []Task, edges []Edge, positions map[string]int) (map[string]int, map[string][]TaskRef) {
	ranks, groups := make(map[string]int), make(map[string][]TaskRef)
	for goal, rank := range positions {
		if rank <= 0 {
			continue
		}
		group, err := ExecutionScope(tasks, edges, "goal", goal, true)
		groups[goal] = group
		if err != nil {
			continue
		}
		for _, task := range group {
			key := task.GoalID + "/" + task.ID
			if ranks[key] == 0 || rank < ranks[key] {
				ranks[key] = rank
			}
		}
	}
	return ranks, groups
}

// PriorityOccupant describes an actual slot, including workers still stopping.
type PriorityOccupant struct {
	Task              TaskRef
	CanStop, Stopping bool
	Started           time.Time
}

type AdmissionPlan struct {
	Start, Hold, Stop []TaskRef
	Slots             int
}

// PriorityAdmission reserves yielded slots and touches together, so a worker
// finishing its stop early cannot reclaim a higher-ranked candidate's place.
func PriorityAdmission(candidates []TaskRef, occupied []PriorityOccupant, ranks map[string]int, groups map[int][]TaskRef, limit int, shared []string) AdmissionPlan {
	occupied = slices.Clone(occupied)
	var plan AdmissionPlan
	var actual, reserved []TaskRef
	stopping := 0
	for _, slot := range occupied {
		actual = append(actual, slot.Task)
		if slot.Stopping {
			stopping++
		}
	}
	for _, task := range candidates {
		task.Touches = slices.Clone(task.Touches)
		if blockedBy(task, reserved, shared) {
			continue
		}
		immediate := !blockedBy(task, actual, shared)
		started := min(len(plan.Start), max(0, limit-len(occupied)))
		space := limit - (len(occupied) - stopping) - len(plan.Hold) - started
		if !immediate || started >= max(0, limit-len(occupied)) || space <= 0 {
			stops, ok := priorityStops(task, occupied, ranks, groups[ranks[task.GoalID+"/"+task.ID]], 1-space, shared)
			if ok {
				for _, index := range stops {
					occupied[index].Stopping = true
					plan.Stop = append(plan.Stop, occupied[index].Task)
					stopping++
				}
				plan.Hold = append(plan.Hold, task)
				reserved = append(reserved, task)
				continue
			}
		}
		if immediate {
			plan.Start = append(plan.Start, task)
			reserved = append(reserved, task)
		}
	}
	plan.Slots = min(limit-len(occupied), limit-(len(occupied)-stopping)-len(plan.Hold))
	return plan
}

func priorityStops(task TaskRef, occupied []PriorityOccupant, ranks map[string]int, group []TaskRef, needed int, shared []string) ([]int, bool) {
	rank := ranks[task.GoalID+"/"+task.ID]
	if rank <= 0 || task.Isolated {
		return nil, false
	}
	var stops, extra []int
	for index, slot := range occupied {
		if slot.Stopping {
			continue
		}
		otherRank := ranks[slot.Task.GoalID+"/"+slot.Task.ID]
		canStop := slot.CanStop && !slot.Task.Isolated && (otherRank == 0 || otherRank > rank)
		if blockedBy(task, []TaskRef{slot.Task}, shared) {
			if !canStop {
				return nil, false
			}
			stops = append(stops, index)
		} else if canStop {
			extra = append(extra, index)
		}
	}
	slices.SortStableFunc(extra, func(a, b int) int {
		left, right := occupied[a], occupied[b]
		leftOverlap, rightOverlap := blockedBy(left.Task, group, shared), blockedBy(right.Task, group, shared)
		if leftOverlap != rightOverlap {
			if leftOverlap {
				return -1
			}
			return 1
		}
		leftRank, rightRank := ranks[left.Task.GoalID+"/"+left.Task.ID], ranks[right.Task.GoalID+"/"+right.Task.ID]
		if leftRank != rightRank {
			if leftRank == 0 {
				return -1
			}
			if rightRank == 0 {
				return 1
			}
			return cmp.Compare(rightRank, leftRank)
		}
		return right.Started.Compare(left.Started)
	})
	for _, index := range extra {
		if len(stops) >= needed {
			break
		}
		stops = append(stops, index)
	}
	return stops, len(stops) >= needed
}
