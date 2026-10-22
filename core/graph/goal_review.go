package graph

import (
	"path"
	"sort"
	"strings"
)

const reviewTouchLimit = 50

// WithGoalReview appends the final whole-Goal review without changing inputs.
func WithGoalReview(tasks []Task, edges []Edge) ([]Task, []Edge) {
	if len(tasks) < 2 || strings.HasPrefix(tasks[0].GoalID, "theora-") {
		return tasks, edges
	}
	for _, task := range tasks {
		if task.ID == "goal-review" {
			return tasks, edges
		}
	}
	touches, allowed := GoalReviewPaths(tasks)
	goal := tasks[0].GoalID
	links := append([]Edge(nil), edges...)
	for _, task := range tasks {
		links = append(links, Edge{GoalID: goal, From: task.ID, To: "goal-review"})
	}
	out := append([]Task(nil), tasks...)
	out = append(out, Task{GoalID: goal, ID: "goal-review", Title: "Goal 전체 리뷰", Spec: "이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.", Status: Pending, Touches: touches, Allowed: allowed})
	return out, links
}

// GoalReviewPaths computes the whole-Goal scope from its non-review Tasks.
func GoalReviewPaths(tasks []Task) (touches, allowed []string) {
	prose := false
	for _, task := range tasks {
		touches = append(touches, task.Touches...)
		allowed = append(allowed, task.Allowed...)
		prose = prose || len(task.Allowed) == 0
	}
	touches, allowed = reviewPaths(touches, -1), reviewPaths(allowed, -1)
	if prose {
		allowed = nil
	}
	for depth := reviewDepth(touches, allowed) - 1; len(touches) > reviewTouchLimit || len(allowed) > 100; depth-- {
		touches, allowed = reviewPaths(touches, depth), reviewPaths(allowed, depth)
	}
	return touches, allowed
}

// ReviewTouches narrows the whole-Goal review to the files the review saw.
// Prefix-shortening a file list can leave the declared allowed paths, so an
// oversized or empty result keeps the registered union by returning nothing.
func ReviewTouches(files, allowed []string) []string {
	set := map[string]bool{}
	for _, file := range files {
		if file == "" || (len(allowed) > 0 && !CoversPath(allowed, file)) {
			continue
		}
		set[file] = true
	}
	out := make([]string, 0, len(set))
	for file := range set {
		out = append(out, file)
	}
	sort.Strings(out)
	if len(out) == 0 || len(out) > reviewTouchLimit {
		return nil
	}
	return out
}

func reviewDepth(groups ...[]string) int {
	depth := 0
	for _, paths := range groups {
		for _, value := range paths {
			n := len(strings.Split(strings.TrimSuffix(value, "/"), "/"))
			if n > depth {
				depth = n
			}
		}
	}
	return depth
}

func reviewPaths(paths []string, depth int) []string {
	set := map[string]bool{}
	for _, value := range paths {
		value = strings.ReplaceAll(value, `\`, "/")
		trailing := strings.HasSuffix(value, "/")
		value = path.Clean(value)
		if trailing && value != "." {
			value += "/"
		}
		parts := strings.Split(strings.TrimSuffix(value, "/"), "/")
		if depth == 0 {
			value = "."
		} else if depth > 0 && len(parts) > depth {
			value = strings.Join(parts[:depth], "/") + "/"
		}
		set[value] = true
	}
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
