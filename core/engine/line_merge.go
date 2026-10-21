package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

func (e *Engine) commitLineBudget(ctx context.Context, a *attemptState, repo Git, path, head, code string, fast bool, rerun *bool) (string, error) {
	a.budgetCodeCommit = code
	if !fast && e.deps.MeasureLines != nil {
		if _, _, err := e.measureAndGrantLines(ctx, a, path, head); err != nil {
			// Keep parser diagnostics on a gate row and retain the code tree
			// for the existing merged-tree fix-round path.
			return "", e.mergedGate(ctx, a, path, head, code, rerun, err)
		}
	}
	if e.deps.ReadLineBudget == nil {
		return code, nil
	}
	cap, grants, err := e.lineLimits(ctx, a.task, head)
	if err != nil {
		return "", err
	}
	if len(grants) == 0 {
		return code, nil
	}
	data, err := json.MarshalIndent(cap, "", "  ")
	if err != nil {
		return "", err
	}
	var message strings.Builder
	fmt.Fprintf(&message, "Budget %s/%s\n", a.task.GoalID, a.task.ID)
	var keys []string
	for key := range grants {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(&message, "\nBudget-Grant: %s %d→%d", key, cap.values()[key]-grants[key], cap.values()[key])
	}
	return repo.CommitBudget(ctx, path, append(data, '\n'), message.String())
}
