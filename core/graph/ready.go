package graph

import (
	"cmp"
	"encoding/json"
	"path"
	"slices"
	"strconv"
	"strings"
)

func Ready(tasks []Task, edges []Edge) []TaskRef {
	states := make(map[taskKey]Status, len(tasks))
	seqs := make(map[taskKey]int, len(tasks))
	for _, task := range tasks {
		key := taskKey{task.GoalID, task.ID}
		states[key] = task.Status
		seqs[key] = task.Seq
	}
	counts := make(map[taskKey]int)
	waiting := make(map[taskKey]bool)
	for _, edge := range edges {
		key := taskKey{edge.GoalID, edge.To}
		counts[key]++
		if states[taskKey{edge.SourceGoal(), edge.From}] != Done {
			waiting[key] = true
		}
	}
	var result []TaskRef
	for _, task := range tasks {
		if (task.Status == Pending || task.Status == ReadyStatus) && !waiting[taskKey{task.GoalID, task.ID}] {
			result = append(result, taskRef(task))
		}
	}
	slices.SortFunc(result, func(a, b TaskRef) int {
		if order := cmp.Compare(seqs[taskKey{a.GoalID, a.ID}], seqs[taskKey{b.GoalID, b.ID}]); order != 0 {
			return order
		}
		if order := cmp.Compare(counts[taskKey{a.GoalID, a.ID}], counts[taskKey{b.GoalID, b.ID}]); order != 0 {
			return order
		}
		if order := cmp.Compare(a.ID, b.ID); order != 0 {
			return order
		}
		return cmp.Compare(a.GoalID, b.GoalID)
	})
	return result
}

// ExclusionTouches preserves an empty declaration as a global lock.
func ExclusionTouches(task Task) []string {
	if len(task.Touches) == 0 {
		return nil
	}
	result := slices.Clone(task.Touches)
	for _, claim := range task.Claims {
		if !slices.Contains(result, claim) {
			result = append(result, claim)
		}
	}
	return result
}

func taskRef(task Task) TaskRef {
	r := TaskRef{GoalID: task.GoalID, ID: task.ID, Touches: ExclusionTouches(task), Isolated: task.Compare != "", GoalReview: task.GoalReview}
	if r.Isolated {
		var meta struct {
			Pair int `json:"pair"`
		}
		// Invalid metadata remains isolated; the attempt validates it before use.
		if err := json.Unmarshal([]byte(task.Compare), &meta); err == nil && meta.Pair > 0 {
			r.Pair = task.GoalID + "#" + strconv.Itoa(meta.Pair)
		}
	}
	return r
}

// Slot limits belong to the caller.
func Startable(ready []TaskRef, running []Task, shared []string) []TaskRef {
	active := make([]TaskRef, 0, len(running)+len(ready))
	for _, task := range running {
		active = append(active, taskRef(task))
	}
	var result []TaskRef
	for _, task := range ready {
		if blockedBy(task, active, shared) {
			continue
		}
		task.Touches = slices.Clone(task.Touches)
		result = append(result, task)
		active = append(active, task)
	}
	return result
}

func TouchWaits(waiting, active []TaskRef, shared []string) map[string][]string {
	waits := map[string][]string{}
	for _, task := range waiting {
		key := task.GoalID + "/" + task.ID
		for _, other := range active {
			if task.GoalID == other.GoalID && task.ID == other.ID {
				continue
			}
			if !task.Isolated && !other.Isolated && TouchesBlock(task.Touches, other.Touches, shared) {
				waits[key] = append(waits[key], other.GoalID+"/"+other.ID)
			}
		}
	}
	return waits
}

func blockedBy(task TaskRef, active []TaskRef, shared []string) bool {
	for _, other := range active {
		if task.GoalID == other.GoalID && task.ID == other.ID {
			return true
		}
		if !task.Isolated && !other.Isolated && TouchesBlock(task.Touches, other.Touches, shared) {
			return true
		}
	}
	return false
}

func TouchesBlock(a, b []string, shared []string) bool {
	// Filtering shared paths must not turn a nonempty declaration into a global lock.
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	a, b = exclusiveTouches(a, shared), exclusiveTouches(b, shared)
	return len(a) > 0 && len(b) > 0 && TouchesOverlap(a, b)
}

func exclusiveTouches(touches, shared []string) []string {
	var result []string
	for _, touch := range touches {
		if !slices.ContainsFunc(shared, func(prefix string) bool {
			return containsPath(prefix, touch)
		}) {
			result = append(result, touch)
		}
	}
	return result
}

func containsPath(parent, child string) bool {
	parent = strings.TrimSuffix(normalizedPrefix(parent), "/")
	child = strings.TrimSuffix(normalizedPrefix(child), "/")
	return parent == "" || child == parent || strings.HasPrefix(child, parent+"/")
}

func TouchesOverlap(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	for _, left := range a {
		for _, right := range b {
			if containsPath(left, right) || containsPath(right, left) {
				return true
			}
		}
	}
	return false
}

func PrefixesOverlap(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	for _, left := range a {
		x := normalizedPrefix(left)
		for _, right := range b {
			y := normalizedPrefix(right)
			if strings.HasPrefix(x, y) || strings.HasPrefix(y, x) {
				return true
			}
		}
	}
	return false
}

func normalizedPrefix(value string) string {
	value = strings.ToLower(strings.ReplaceAll(value, `\`, "/"))
	clean := path.Clean(value)
	if clean == "." {
		return ""
	}
	if strings.HasSuffix(value, "/") {
		clean += "/"
	}
	return clean
}
