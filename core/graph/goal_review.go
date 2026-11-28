package graph

import (
	"fmt"
	"path"
	"sort"
	"strings"
)

const reviewTouchLimit = 50

func WithGoalReview(goal Goal, tasks []Task, edges []Edge, title string) ([]Task, []Edge) {
	if goal.Compare || len(tasks) < 2 {
		return tasks, edges
	}
	used := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		if task.GoalReview || task.Compare != "" {
			return tasks, edges
		}
		used[task.ID] = true
	}
	reviewID := uniqueGoalReviewID(used)
	touches, allowed := GoalReviewPaths(tasks)
	goalID := tasks[0].GoalID
	links := append([]Edge(nil), edges...)
	for _, task := range tasks {
		links = append(links, Edge{GoalID: goalID, From: task.ID, To: reviewID})
	}
	out := append([]Task(nil), tasks...)
	out = append(out, Task{GoalID: goalID, ID: reviewID, Title: title, Spec: "이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.", Status: Pending, Touches: touches, Allowed: allowed, GoalReview: true})
	return out, links
}

func uniqueGoalReviewID(used map[string]bool) string {
	if !used["goal-review"] {
		return "goal-review"
	}
	for n := 2; ; n++ {
		id := fmt.Sprintf("goal-review-%d", n)
		if !used[id] {
			return id
		}
	}
}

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

// Prefix-shortening can escape allowed paths; nil lets the caller keep the registered union.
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
