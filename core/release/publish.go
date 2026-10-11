package release

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (rn *Runner) publicationPending(ctx context.Context, goals []graph.Goal) (bool, error) {
	for _, goal := range goals {
		if goal.LandedCommit == "" && goal.PR == 0 {
			_, exists, err := rn.Git.BranchHead(ctx, "goal/"+goal.ID)
			if err != nil {
				return false, err
			}
			if exists {
				return true, nil
			}
		}
		if goal.PR != 0 {
			reviews, err := rn.pendingReviews(ctx, goal)
			if err != nil {
				return false, err
			}
			if len(reviews) != 0 {
				return true, nil
			}
		}
	}
	return false, nil
}

// Publish runs only in the landing worker; network errors never fail Tasks.
func (rn *Runner) Publish(ctx context.Context) {
	goals, err := rn.Store.Goals(ctx)
	if err != nil {
		rn.Logger.Warn("Goal publication lookup failed", "reason", err.Error())
		return
	}
	for _, goal := range goals {
		if err := rn.publishGoal(ctx, &goal); err != nil {
			rn.Logger.Warn("Goal publication failed", "goal", goal.ID, "reason", err.Error())
			continue
		}
		if goal.PR != 0 {
			if err := rn.commentReviews(ctx, goal); err != nil {
				rn.Logger.Warn("Task review comment failed", "goal", goal.ID, "reason", err.Error())
			}
		}
	}
}

func (rn *Runner) publishGoal(ctx context.Context, goal *graph.Goal) error {
	if goal.PR != 0 || goal.LandedCommit != "" {
		return nil
	}
	_, exists, err := rn.Git.BranchHead(ctx, "goal/"+goal.ID)
	if err != nil || !exists {
		return err
	}
	remote, ok, err := rn.Git.Upstream(ctx, rn.Branch)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("main upstream is absent")
	}
	err = rn.Git.Push(ctx, remote, "goal/"+goal.ID)
	rn.Host.PushState(err != nil)
	if err != nil {
		return fmt.Errorf("Goal push failed (exit %d)", commandExit(err))
	}
	tasks, err := rn.Store.Tasks(ctx, goal.ID)
	if err != nil {
		return err
	}
	card := goalCard(*goal, tasks)
	if err := rn.publishIssue(ctx, goal, card); err != nil {
		return err
	}
	if goal.Issue != 0 {
		card = fmt.Sprintf("Closes #%d\n\n", goal.Issue) + card
	}
	return rn.publishPR(ctx, goal, card)
}

func (rn *Runner) publishPR(ctx context.Context, goal *graph.Goal, card string) error {
	n, _, _, found, _, err := rn.Hosting.OpenPR(ctx, rn.Branch, "goal/"+goal.ID)
	if err != nil {
		return err
	}
	if !found {
		path, remove, err := body(card)
		if err != nil {
			return err
		}
		defer remove()
		n, _, _, err = rn.Hosting.CreatePR(ctx, rn.Branch, "goal/"+goal.ID, goal.Title, path)
		if err != nil {
			return err
		}
	}
	if err := rn.Store.SetGoalPR(ctx, goal.ID, n); err != nil {
		return err
	}
	goal.PR = n
	return nil
}

func (rn *Runner) publishIssue(ctx context.Context, goal *graph.Goal, card string) error {
	if goal.Issue != 0 || strings.HasPrefix(goal.ID, "theora-") {
		return nil
	}
	path, remove, err := body("This is a backup copy; the local Theora Goal card is authoritative.\n\n" + card)
	if err != nil {
		return err
	}
	defer remove()
	n, _, _, err := rn.Hosting.CreateIssue(ctx, goal.Title, path)
	if err != nil {
		return err
	}
	if err := rn.Store.SetGoalIssue(ctx, goal.ID, n); err != nil {
		return err
	}
	goal.Issue = n
	return nil
}

func goalCard(goal graph.Goal, tasks []graph.Task, merged ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s\n\n## Summary\n\n%s\n\n## Specification\n\n%s\n\n## Tasks\n", goal.ID, goal.Title, goal.Summary, goal.Spec)
	for _, task := range tasks {
		mark := " "
		if task.Status == graph.Done || (len(merged) > 0 && task.ID == merged[0]) {
			mark = "x"
		}
		fmt.Fprintf(&b, "- [%s] %s: %s\n", mark, task.ID, task.Title)
	}
	fmt.Fprintf(&b, "\n## Design\n\n%s\n", goal.Design)
	return b.String()
}

func (rn *Runner) pendingReviews(ctx context.Context, goal graph.Goal) ([]store.Run, error) {
	tasks, err := rn.Store.Tasks(ctx, goal.ID)
	if err != nil {
		return nil, err
	}
	var pending []store.Run
	for _, task := range tasks {
		runs, err := rn.Store.Runs(ctx, graph.TaskRef{GoalID: goal.ID, ID: task.ID}, nil)
		if err != nil {
			return nil, err
		}
		for _, run := range runs {
			if run.Stage != "review" || (run.Status != "succeeded" && run.Failure != graph.ReviewRejected) {
				continue
			}
			events, err := rn.Store.Events(ctx, run.ID)
			if err != nil {
				return nil, err
			}
			sent := false
			for _, event := range events {
				if event.Kind == "note" && event.Payload == fmt.Sprintf(`{"task_review_pr":%d}`, goal.PR) {
					sent = true
				}
			}
			if !sent {
				pending = append(pending, run)
			}
		}
	}
	return pending, nil
}

func (rn *Runner) commentReviews(ctx context.Context, goal graph.Goal) error {
	runs, err := rn.pendingReviews(ctx, goal)
	if err != nil {
		return err
	}
	for _, run := range runs {
		var review agent.Review
		if err := json.Unmarshal([]byte(run.Result), &review); err != nil {
			return err
		}
		var b strings.Builder
		fmt.Fprintf(&b, "## Task review: %s/%s\n\nAttempt %d, round %d, run %d\n\nVerdict: %s\n\n", goal.ID, run.TaskID, run.Attempt, run.Round, run.ID, review.Verdict)
		writeReleaseFindings(&b, review.Findings, "")
		path, remove, err := body(b.String())
		if err != nil {
			return err
		}
		_, err = rn.Hosting.CommentPR(ctx, goal.PR, path)
		remove()
		if err != nil {
			return err
		}
		if err := rn.Store.AppendEvent(ctx, run.ID, "note", fmt.Sprintf(`{"task_review_pr":%d}`, goal.PR), rn.Clock.Now()); err != nil {
			return err
		}
	}
	return nil
}

func (rn *Runner) checkPRState(ctx context.Context, r *Run) error {
	state, records, err := rn.Hosting.PRState(ctx, r.Result.PR)
	if recErr := rn.records(ctx, r, records, nil, false); recErr != nil {
		return recErr
	}
	if err != nil || state != "MERGED" {
		rn.Logger.Warn("landed PR is not marked merged", "goal", r.Task.GoalID, "pr", r.Result.PR)
	}
	return nil
}
