package release

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type Runner struct {
	Store               *store.Store
	Git                 Git
	Hosting             Hosting
	Clock               Clock
	Logger              *slog.Logger
	Host                Host
	ProjectPath, Branch string
	Wake                func()
	SkipGate            bool
}
type Target struct {
	Task graph.Task
	Head string
}

func (rn *Runner) Path() string { return filepath.Join(rn.ProjectPath, ".theora", "worktrees", "land") }
func (rn *Runner) Reset(ctx context.Context) error {
	runs, err := rn.Store.RunningReleaseRuns(ctx)
	if err != nil {
		return err
	}
	for _, run := range runs {
		children, err := rn.Store.Runs(ctx, graph.TaskRef{GoalID: run.GoalID, ID: run.TaskID}, nil)
		if err != nil {
			return err
		}
		for _, child := range children {
			if child.Stage == "gate" && child.Status == "running" && child.Worktree == run.Worktree {
				if err := rn.Store.FinishRun(ctx, child.ID, "interrupted", graph.Interrupted, child.Result, child.Usage, rn.Clock.Now()); err != nil {
					return err
				}
			}
		}
		addition, err := rn.taskAddition(ctx, run)
		if err != nil {
			return err
		}
		if addition != nil {
			if err := rn.publishTask(ctx, run, addition); err != nil {
				return err
			}
		} else if err := rn.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, rn.Clock.Now()); err != nil {
			return err
		}
	}
	if err := rn.completeTasks(ctx); err != nil {
		return err
	}
	if err := rn.markPast(ctx); err != nil {
		return err
	}
	return rn.Host.RemoveTree(ctx, rn.Path())
}
func (rn *Runner) markPast(ctx context.Context) error {
	main, ok, err := rn.Git.BranchHead(ctx, rn.Branch)
	if err != nil || !ok {
		return err
	}
	goals, err := rn.Store.Goals(ctx)
	if err != nil {
		return err
	}
	for _, goal := range goals {
		if goal.LandedCommit != "" {
			continue
		}
		if err := rn.markPastGoal(ctx, goal, main); err != nil {
			return err
		}
	}
	return nil
}
func (rn *Runner) markPastGoal(ctx context.Context, goal graph.Goal, main string) error {
	_, exists, err := rn.Git.BranchHead(ctx, "goal/"+goal.ID)
	if err != nil || exists {
		return err
	}
	tasks, err := rn.Store.Tasks(ctx, goal.ID)
	if err != nil {
		return err
	}
	status := graph.GoalStatus(tasks)
	if status != "done" && status != "closed" {
		return nil
	}
	task, _, err := rn.Store.LatestGoalMergedTask(ctx, goal.ID, rn.Git.IsAncestor)
	if errors.Is(err, store.ErrTaskNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	ancestor, err := rn.Git.IsAncestor(ctx, task.MergedCommit, main)
	if err != nil {
		return err
	}
	if !ancestor {
		rn.Logger.Warn("past Goal is not on main", "goal", goal.ID)
		return nil
	}
	return rn.Store.MarkGoalLanded(ctx, goal.ID, task.MergedCommit, goal.Design)
}

func (rn *Runner) Next(ctx context.Context, busy bool) (Target, bool, error) {
	if busy || rn.Hosting == nil {
		return Target{}, false, nil
	}
	if err := rn.completeTasks(ctx); err != nil {
		return Target{}, false, err
	}
	// Local main can lag after a successful push, even while provider admission
	// is paused. Use this worker rather than making network work block the tick.
	behind, err := rn.localBehind(ctx)
	if err != nil {
		return Target{}, false, err
	}
	goals, err := rn.Store.Goals(ctx)
	if err != nil {
		return Target{}, false, err
	}
	pending, err := rn.publicationPending(ctx, goals)
	if err != nil {
		return Target{}, false, err
	}
	if !rn.Host.CanStart() {
		return Target{}, behind || pending, nil
	}
	selected, err := rn.selectGoal(ctx, goals)
	return selected, selected.Head != "" || behind || pending, err
}

func (rn *Runner) selectGoal(ctx context.Context, goals []graph.Goal) (Target, error) {
	var selected Target
	var earliest time.Time
	for _, goal := range goals {
		t, at, err := rn.goalTarget(ctx, goal)
		if err != nil {
			return Target{}, err
		}
		if t.Head == "" {
			continue
		}
		if selected.Head == "" || at.Before(earliest) {
			selected, earliest = t, at
		}
	}
	return selected, nil
}
func (rn *Runner) goalTarget(ctx context.Context, goal graph.Goal) (Target, time.Time, error) {
	if goal.LandedCommit != "" || goal.PR == 0 {
		return Target{}, time.Time{}, nil
	}
	tasks, err := rn.Store.Tasks(ctx, goal.ID)
	if err != nil {
		return Target{}, time.Time{}, err
	}
	if len(tasks) == 0 || graph.GoalStatus(tasks) != "done" {
		return Target{}, time.Time{}, nil
	}
	head, exists, err := rn.Git.BranchHead(ctx, "goal/"+goal.ID)
	if err != nil || !exists {
		return Target{}, time.Time{}, err
	}
	limited, err := rn.atFixLimit(ctx, goal.ID, head)
	if err != nil || limited {
		return Target{}, time.Time{}, err
	}
	task, at, err := rn.Store.LatestGoalMergedTask(ctx, goal.ID, rn.Git.IsAncestor)
	return Target{Task: task, Head: head}, at, err
}
func (rn *Runner) localBehind(ctx context.Context) (bool, error) {
	remote, ok, err := rn.Git.Upstream(ctx, rn.Branch)
	if err != nil || !ok {
		return false, err
	}
	target := remote + "/" + rn.Branch
	head, _, err := rn.Git.MergeBase(ctx, target, target)
	if err != nil {
		return false, err
	}
	local, exists, err := rn.Git.BranchHead(ctx, rn.Branch)
	if err != nil {
		return false, err
	}
	if !exists {
		return true, nil
	}
	if local == head {
		return false, nil
	}
	return rn.Git.IsAncestor(ctx, local, head)
}
