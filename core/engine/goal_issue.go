package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) startIssues(ctx context.Context) error {
	if e.deps.Hosting == nil || e.issue != nil || e.pendingSwitch() || !e.retryReady("issue") {
		return nil
	}
	copies, err := e.deps.Store.IssueCopies(ctx)
	if err != nil {
		return err
	}
	var pending []store.IssueCopy
	for _, copy := range copies {
		if issuePending(copy) {
			pending = append(pending, copy)
		}
	}
	if len(pending) > 0 {
		e.startBackground(ctx, &e.issue, &backgroundJob{}, func(workCtx context.Context) error {
			failed := false
			for _, copy := range pending {
				if workCtx.Err() != nil {
					break
				}
				if err := e.syncIssue(workCtx, copy); err != nil {
					failed = true
				}
			}
			if failed {
				e.retryLater("issue")
			}
			return nil
		})
	}
	return nil
}

func issueHash(body string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(body))) }

func issuePending(copy store.IssueCopy) bool {
	if copy.Goal.Issue == 0 || copy.Card != issueHash(issueCard(copy.Goal, copy.Tasks)) {
		return true
	}
	for _, task := range copy.Tasks {
		if task.Status == graph.Done && !copy.Noted[task.ID] {
			return true
		}
	}
	status := graph.GoalStatus(copy.Tasks)
	return len(copy.Tasks) > 0 && (status == "done" || status == "closed")
}

func (e *Engine) syncIssue(ctx context.Context, copy store.IssueCopy) error {
	if err := e.syncIssueCard(ctx, &copy); err != nil {
		return err
	}
	if err := e.syncIssueComments(ctx, copy); err != nil {
		return err
	}
	return e.closeIssue(ctx, copy)
}

func (e *Engine) syncIssueCard(ctx context.Context, copy *store.IssueCopy) error {
	body := issueCard(copy.Goal, copy.Tasks)
	hash := issueHash(body)
	if copy.Goal.Issue != 0 && copy.Card == hash {
		return nil
	}
	step := "merge_edit"
	if copy.Goal.Issue == 0 {
		step = "create"
	}
	records, err := e.issueBody(ctx, &copy.Goal, step, body)
	if err != nil {
		e.issueWarn(graph.Task{GoalID: copy.Goal.ID}, step, records)
		return err
	}
	// Keep acknowledged sends durable even when shutdown cancelled the network context.
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	if step == "create" {
		var written bool
		written, err = e.deps.Store.SetGoalIssueIfMissing(writeCtx, copy.Goal.ID, copy.Goal.Issue)
		if err == nil && !written {
			err = errors.New("Goal issue number already recorded")
		}
	}
	if err == nil {
		err = e.deps.Store.SetIssueCard(writeCtx, copy.Goal.ID, hash)
	}
	cancel()
	if err != nil {
		e.issueWarn(graph.Task{GoalID: copy.Goal.ID}, step+"_record", nil)
		return err
	}
	copy.Card = hash
	return nil
}

func (e *Engine) syncIssueComments(ctx context.Context, copy store.IssueCopy) error {
	for _, task := range copy.Tasks {
		if task.Status != graph.Done || copy.Noted[task.ID] {
			continue
		}
		comment, err := e.issueReviews(ctx, task, task.MergedCommit)
		if err == nil {
			var records []gitops.CommandResult
			records, err = e.issueBody(ctx, &copy.Goal, "merge_comment", comment)
			if err != nil {
				e.issueWarn(task, "merge_comment", records)
			}
		} else {
			e.issueWarn(task, "merge_reviews", nil)
		}
		if err != nil {
			return err
		}
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		err = e.deps.Store.SetIssueNoted(writeCtx, ref(task))
		cancel()
		if err != nil {
			e.issueWarn(task, "comment_record", nil)
			return err
		}
	}
	return nil
}

func (e *Engine) closeIssue(ctx context.Context, copy store.IssueCopy) error {
	if len(copy.Tasks) == 0 {
		return nil
	}
	status := graph.GoalStatus(copy.Tasks)
	if status != "done" && status != "closed" {
		return nil
	}
	text := ""
	var merges []goalReviewMerge
	for _, task := range copy.Tasks {
		if status == "done" {
			merges = append(merges, goalReviewMerge{DiffRange: agent.DiffRange{To: task.MergedCommit}})
		}
		if status == "closed" && task.Status != graph.Done {
			text = "Closed: " + strings.TrimPrefix(task.BlockedReason, "closed: ")
		}
	}
	if status == "done" {
		latest, err := e.latestGoalMerge(ctx, merges, "")
		if err != nil {
			e.issueWarn(graph.Task{GoalID: copy.Goal.ID}, "close_commit", nil)
			return err
		}
		text = "Merged into main: " + latest.To
	}
	callCtx, cancel := e.deps.Clock.WithTimeout(ctx, 2*time.Minute)
	records, err := e.deps.Hosting.CloseIssue(callCtx, copy.Goal.Issue, text)
	cancel()
	closed := 1
	if err != nil {
		closed = -1
		e.issueWarn(graph.Task{GoalID: copy.Goal.ID}, "close", records)
	}
	writeCtx, finish := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer finish()
	recordErr := e.deps.Store.SetIssueClosed(writeCtx, copy.Goal.ID, closed)
	if recordErr != nil {
		e.issueWarn(graph.Task{GoalID: copy.Goal.ID}, "close_record", nil)
	}
	return errors.Join(err, recordErr)
}

// Hosting create/edit/comment accept a body file; close accepts plain text.
func (e *Engine) issueBody(ctx context.Context, goal *graph.Goal, step, text string) ([]gitops.CommandResult, error) {
	file, err := os.CreateTemp("", "theora-issue-*.md")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(text)
	err = errors.Join(err, file.Close())
	if err != nil {
		return nil, err
	}
	callCtx, cancel := e.deps.Clock.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	switch step {
	case "create":
		number, _, records, err := e.deps.Hosting.CreateIssue(callCtx, goal.Title, file.Name())
		if err == nil {
			goal.Issue = number
		}
		return records, err
	case "merge_edit":
		return e.deps.Hosting.EditIssue(callCtx, goal.Issue, file.Name())
	default:
		return e.deps.Hosting.CommentIssue(callCtx, goal.Issue, file.Name())
	}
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

func (e *Engine) issueWarn(task graph.Task, event string, records []gitops.CommandResult) {
	exit := -1
	if len(records) > 0 {
		exit = records[len(records)-1].ExitCode
	}
	e.deps.Logger.Warn("Goal issue update failed", "goal", task.GoalID, "task", task.ID, "event", event, "exit", exit)
}
