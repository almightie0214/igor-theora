package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) submitNotice(ctx context.Context, a *attemptState, submit agent.Submit) (string, error) {
	tree, files, err := e.deps.Git.SubmitTree(ctx, a.worktree, a.base)
	if err != nil {
		return "", fmt.Errorf("inspect submit tree: %w", err)
	}
	e.relevantNote(ctx, a, "submit_files", files)
	if notice, err := e.checkSubmitScope(ctx, a, submit, tree, files); err != nil || notice != "" {
		return notice, err
	}
	return e.checkCause(ctx, a, submit, tree)
}

func (e *Engine) checkSubmitScope(ctx context.Context, a *attemptState, submit agent.Submit, tree string, files []string) (string, error) {
	if len(a.task.Allowed) == 0 {
		return "", nil
	}
	stated := make(map[string]bool, len(submit.Adjacent))
	for _, entry := range submit.Adjacent {
		stated[entry.File] = true
	}
	var missing []string
	for _, file := range files {
		if !graph.CoversPath(a.task.Allowed, file) && !stated[file] {
			missing = append(missing, file)
		}
	}
	if len(missing) == 0 {
		return "", nil
	}
	slices.Sort(missing)
	allowed := slices.Clone(a.task.Allowed)
	slices.Sort(allowed)
	data, err := json.Marshal(struct {
		Base, Tree       string
		Allowed, Missing []string
	}{a.base, tree, allowed, missing})
	if err != nil {
		return "", fmt.Errorf("encode submit scope: %w", err)
	}
	header := fmt.Sprintf("submit scope notice: %x", sha256.Sum256(data))
	seen, err := e.storedSubmitNotice(ctx, a, header)
	if err != nil || seen {
		return "", err
	}
	var notice strings.Builder
	notice.WriteString(header + "\nNot submitted yet: changes outside allowed paths lack file-specific grounds.\n")
	notice.WriteString("The remaining calls in this response were discarded. This notice is not a finding and does not belong in dispositions; it does not replace the write-time Direction check.\n")
	notice.WriteString("Do not delete explanations to hide a scope problem. A resubmission can reach review while grounds are still missing: neither an explanation nor a previously stored notice automatically approves the change or waives the grounds obligation.\n")
	notice.WriteString("For necessary changes, add adjacent grounds; revert only your own unnecessary changes. For an explicit spec exception, identify the file and spec basis in summary (not notes). Resubmit after checking; the reviewer makes the final scope judgment, not this check.\nMissing files (JSON strings; if truncated, inspect diff/status for the rest):\n")
	for _, file := range missing {
		name, err := json.Marshal(file)
		if err != nil {
			return "", fmt.Errorf("encode submit path: %w", err)
		}
		notice.WriteString("- " + string(name) + "\n")
	}
	return notice.String(), nil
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
