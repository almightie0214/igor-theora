package release

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func (rn *Runner) commentIssue(ctx context.Context, r *Run, in Input, review agent.Review, fixLimit bool) error {
	if rn.Hosting == nil {
		return nil
	}
	goal, err := rn.Store.Goal(ctx, r.Task.GoalID)
	if err != nil {
		return err
	}
	if goal.Issue == 0 {
		return nil
	}
	text := Comment(in, review, fixLimit)
	if r.Result.Needs == "sync" {
		text = fmt.Sprintf("## Main synchronization needed\n\nmain: %s\nConflict files: %v\n", r.Result.Main, r.Result.Files)
	}
	if r.Result.AddedTask != "" {
		text += fmt.Sprintf("\nTask added: %s/%s (%s)\n", goal.ID, r.Result.AddedTask, r.Result.Needs)
	}
	path, remove, err := body(text)
	if err != nil {
		rn.Logger.Warn("issue comment failed", "goal", goal.ID, "event", "main merge", "exit_code", -1)
		return nil
	}
	defer remove()
	records, cause := rn.Hosting.CommentIssue(ctx, goal.Issue, path)
	if cause != nil {
		rn.Logger.Warn("issue comment failed", "goal", goal.ID, "event", "main merge", "exit_code", issueExit(records, cause))
	}
	return rn.issueRecords(ctx, r, records)
}

func (rn *Runner) closeIssue(ctx context.Context, r *Run, in Input) error {
	if rn.Hosting == nil || len(in.Goals) == 0 || in.Goals[0].Goal.Issue == 0 {
		return nil
	}
	n := in.Goals[0].Goal.Issue
	records, cause := rn.Hosting.CloseIssue(ctx, n, "Merged into main: "+r.Candidate)
	if cause != nil {
		r.Result.IssueCloseFailed = n
		rn.Logger.Warn("issue close failed", "goal", r.Task.GoalID, "event", "main merge", "exit_code", issueExit(records, cause))
	}
	return rn.issueRecords(ctx, r, records)
}

func (rn *Runner) issueRecords(ctx context.Context, r *Run, records []gitops.CommandResult) error {
	// Issue diagnostics may contain private data. Retain argv, exit codes and
	// stdout, but never raw stderr in durable events or console output.
	for i := range records {
		records[i].Stderr = ""
	}
	return rn.records(ctx, r, records, nil, false)
}

func issueExit(records []gitops.CommandResult, err error) int {
	if len(records) > 0 {
		return records[len(records)-1].ExitCode
	}
	return commandExit(err)
}
