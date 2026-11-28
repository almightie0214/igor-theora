package graph

import (
	"strconv"
	"strings"
)

func parsePositiveInt(s string) (int, bool) {
	if len(s) == 0 || s[0] < '1' || s[0] > '9' {
		return 0, false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func GoalID(seq int) string {
	if seq <= 0 {
		return ""
	}
	return "G-" + strconv.Itoa(seq)
}

func ParseGoalID(id string) (int, bool) {
	rest, ok := strings.CutPrefix(id, "G-")
	if !ok {
		return 0, false
	}
	return parsePositiveInt(rest)
}

func ValidGoalID(id string) bool {
	_, ok := ParseGoalID(id)
	return ok
}

func TaskID(seq int) string {
	if seq <= 0 {
		return ""
	}
	return "T-" + strconv.Itoa(seq)
}

func ParseTaskID(id string) (int, bool) {
	rest, ok := strings.CutPrefix(id, "T-")
	if !ok {
		return 0, false
	}
	return parsePositiveInt(rest)
}

func ValidTaskID(id string) bool {
	_, ok := ParseTaskID(id)
	return ok
}

func ParseTaskRef(s string) (TaskRef, bool) {
	goal, task, ok := strings.Cut(s, "/")
	if !ok || !ValidGoalID(goal) || !ValidTaskID(task) {
		return TaskRef{}, false
	}
	return TaskRef{GoalID: goal, ID: task}, true
}

func ParseOrdinal(s string) (int, bool) {
	return parsePositiveInt(s)
}
