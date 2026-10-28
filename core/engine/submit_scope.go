package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
)

func (e *Engine) submitNotice(ctx context.Context, a *attemptState, submit agent.Submit) (string, error) {
	if err := e.verifyTaskGit(ctx, a, a.gitExpected, a.runID); err != nil {
		return "", err
	}
	tree, files, err := e.deps.Git.SubmitTree(ctx, a.worktree, a.base)
	if err != nil {
		return "", fmt.Errorf("inspect submit tree: %w", err)
	}
	e.relevantNote(ctx, a, "submit_files", files)
	notice, err := e.checkCause(ctx, a, submit, tree)
	if err != nil || notice != "" {
		return notice, err
	}
	if err := e.writeNote(ctx, a.runID, map[string]string{"task_git_submit": tree}); err != nil {
		return "", err
	}
	a.gitSubmitTree = tree
	return "", nil
}

func (e *Engine) storedSubmitNotice(ctx context.Context, a *attemptState, header string) (bool, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return false, fmt.Errorf("read submit scope runs: %w", err)
	}
	seen := false
	for _, run := range runs {
		if run.Stage != "implement" {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return false, fmt.Errorf("read submit scope events for run %d: %w", run.ID, err)
		}
		for _, event := range events {
			if event.Kind != agent.ToolResult {
				continue
			}
			var item codex.Item
			if err := json.Unmarshal([]byte(event.Payload), &item); err != nil {
				return false, fmt.Errorf("parse submit scope event %d: %w", event.Seq, err)
			}
			first, _, _ := strings.Cut(item.Output, "\n")
			if item.Name == "submit" && first == header {
				seen = true
			}
		}
	}
	return seen, nil
}
