package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) goalIssueLock(goal string) *sync.Mutex {
	e.issueMu.Lock()
	defer e.issueMu.Unlock()
	if e.issueLocks == nil {
		e.issueLocks = make(map[string]*sync.Mutex)
	}
	if e.issueLocks[goal] == nil {
		e.issueLocks[goal] = &sync.Mutex{}
	}
	return e.issueLocks[goal]
}

// Only after the durable done transition, and inside the Goal lock so a later edit cannot publish a card read before an earlier one.
func (e *Engine) mergedIssue(ctx context.Context, task graph.Task, event graph.Event) {
	if (event.Kind != graph.AttemptMerged && event.Kind != graph.ReviewPassed) || e.deps.Hosting == nil {
		return
	}
	lock := e.goalIssueLock(task.GoalID)
	lock.Lock()
	defer lock.Unlock()
	goal, err := e.deps.Store.Goal(ctx, task.GoalID)
	if err != nil {
		e.issueWarn(task, "merge_lookup", nil)
		return
	}
	if goal.Issue == 0 {
		return
	}
	tasks, err := e.deps.Store.Tasks(ctx, goal.ID)
	if err != nil {
		e.issueWarn(task, "merge_card", nil)
		return
	}
	e.sendIssue(ctx, task, goal.Issue, "merge_edit", issueCard(goal, tasks), e.deps.Hosting.EditIssue)
	comment, err := e.issueReviews(ctx, task, event.Commit)
	if err != nil {
		e.issueWarn(task, "merge_reviews", nil)
	} else {
		e.sendIssue(ctx, task, goal.Issue, "merge_comment", comment, e.deps.Hosting.CommentIssue)
	}
	e.closeCompletedIssue(ctx, goal, tasks, task, event)
}

// The Goal lock orders completion publication; the note stops a second done callback from closing the same issue.
func (e *Engine) closeCompletedIssue(ctx context.Context, goal graph.Goal, tasks []graph.Task, task graph.Task, event graph.Event) {
	if len(tasks) == 0 || graph.GoalStatus(tasks) != "done" {
		return
	}
	closed, err := e.issueCloseAttempted(ctx, tasks)
	if err != nil || closed {
		if err != nil {
			e.issueWarn(task, "close_lookup", nil)
		}
		return
	}
	stage := "merge"
	if event.Kind == graph.ReviewPassed {
		stage = "goal_review"
	}
	run, err := e.deps.Store.LastRun(ctx, ref(task), stage)
	if err != nil {
		e.issueWarn(task, "close_lookup", nil)
		return
	}
	if err := e.writeNote(ctx, run.ID, map[string]int{"issue_close_attempted": goal.Issue}); err != nil {
		e.issueWarn(task, "close_note", nil)
		return
	}
	records, err := e.deps.Hosting.CloseIssue(ctx, goal.Issue, "Merged into main: "+event.Commit)
	if err == nil {
		return
	}
	e.issueWarn(task, "close", records)
	// Closing stays cancellable; its failure must still reach the durable notice.
	noteCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := e.writeNote(noteCtx, run.ID, map[string]int{"issue_close_failed": goal.Issue}); err != nil {
		e.issueWarn(task, "close_note", nil)
	}
}

func (e *Engine) issueCloseAttempted(ctx context.Context, tasks []graph.Task) (bool, error) {
	for _, task := range tasks {
		for _, stage := range []string{"merge", "goal_review"} {
			run, err := e.deps.Store.LastRun(ctx, ref(task), stage)
			if errors.Is(err, store.ErrRunNotFound) {
				continue
			}
			if err != nil {
				return false, err
			}
			events, err := e.deps.Store.Events(ctx, run.ID)
			if err != nil {
				return false, err
			}
			for _, event := range events {
				var note struct {
					Number int `json:"issue_close_attempted"`
				}
				if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Number > 0 {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func issueCard(goal graph.Goal, tasks []graph.Task) string {
	var b strings.Builder
	fmt.Fprintf(&b, "This is a backup copy; the local Theora Goal card is authoritative.\n\n# %s: %s\n\n## Summary\n\n%s\n\n## Specification\n\n%s\n\n## Tasks\n", goal.ID, goal.Title, goal.Summary, goal.Spec)
	for _, task := range tasks {
		mark := " "
		if task.Status == graph.Done {
			mark = "x"
		}
		fmt.Fprintf(&b, "- [%s] %s: %s\n", mark, task.ID, task.Title)
	}
	fmt.Fprintf(&b, "\n## Design\n\n%s\n", goal.Design)
	return b.String()
}

func (e *Engine) issueReviews(ctx context.Context, task graph.Task, commit string) (string, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## Task merged: %s/%s\n\nMerged commit: %s\n\n", task.GoalID, task.ID, commit)
	for _, run := range runs {
		if run.Stage != "review" || (run.Status != "succeeded" && run.Failure != graph.ReviewRejected) {
			continue
		}
		var review agent.Review
		if err := json.Unmarshal([]byte(run.Result), &review); err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "## Task review: %s/%s\n\nAttempt %d, round %d, run %d\n\nVerdict: %s\n\n", task.GoalID, task.ID, run.Attempt, run.Round, run.ID, review.Verdict)
		for i, f := range review.Findings {
			fmt.Fprintf(&b, "%d. [%s] %s:%d — %s\n   %s\n", i+1, f.Severity, f.File, f.Line, f.Summary, f.Reason)
			if f.Trigger != "" {
				fmt.Fprintf(&b, "   Trigger: %s\n", f.Trigger)
			}
			if f.Fix != "" {
				fmt.Fprintf(&b, "   Fix: %s\n", f.Fix)
			}
		}
	}
	return b.String(), nil
}

func (e *Engine) sendIssue(ctx context.Context, task graph.Task, number int, event, text string, send func(context.Context, int, string) ([]gitops.CommandResult, error)) {
	file, err := os.CreateTemp("", "theora-issue-*.md")
	if err != nil {
		e.issueWarn(task, event, nil)
		return
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(text)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		e.issueWarn(task, event, nil)
		return
	}
	records, err := send(ctx, number, file.Name())
	if err != nil {
		e.issueWarn(task, event, records)
	}
}

func (e *Engine) issueWarn(task graph.Task, event string, records []gitops.CommandResult) {
	exit := -1
	if len(records) > 0 {
		exit = records[len(records)-1].ExitCode
	}
	e.deps.Logger.Warn("Goal issue update failed", "goal", task.GoalID, "task", task.ID, "event", event, "exit", exit)
}
