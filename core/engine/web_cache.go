package engine

import (
	"context"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/graph"
)

func WebCacheDir(project, goal, task string) string {
	return filepath.Join(project, ".theora", "web", goal, task)
}

func RemoveGoalWebCache(project, goal string) error {
	return os.RemoveAll(WebCacheDir(project, goal, ""))
}

func (e *Engine) removeTaskWebCache(goal, task string) error {
	dir := WebCacheDir(e.deps.ProjectPath, goal, task)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	// A sibling Task can still own a cache; only remove an empty Goal directory.
	_ = os.Remove(filepath.Dir(dir))
	return nil
}

func (e *Engine) resetWebCache(ctx context.Context) {
	dir := WebCacheDir(e.deps.ProjectPath, "", "")
	goals, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		e.deps.Logger.Warn("read web cache", "error", err)
		return
	}
	tasks, _, err := e.graph(ctx)
	if err != nil {
		e.deps.Logger.Warn("read web cache tasks", "error", err)
		return
	}
	keep := make(map[taskKey]bool)
	for _, task := range tasks {
		if task.Status != graph.Done && task.Status != graph.Blocked {
			keep[taskKey{task.GoalID, task.ID}] = true
		}
	}
	for _, goal := range goals {
		if goal.IsDir() {
			e.resetGoalWebCache(goal.Name(), keep)
		}
	}
}

func (e *Engine) resetGoalWebCache(goal string, keep map[taskKey]bool) {
	dir := WebCacheDir(e.deps.ProjectPath, goal, "")
	tasks, err := os.ReadDir(dir)
	if err != nil {
		e.deps.Logger.Warn("read goal web cache", "goal", goal, "error", err)
		return
	}
	for _, task := range tasks {
		if task.IsDir() && !keep[taskKey{goal, task.Name()}] {
			if err := os.RemoveAll(WebCacheDir(e.deps.ProjectPath, goal, task.Name())); err != nil {
				e.deps.Logger.Warn("remove task web cache", "goal", goal, "task", task.Name(), "error", err)
			}
		}
	}
	_ = os.Remove(dir)
}
