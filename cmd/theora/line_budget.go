package main

import (
	"context"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/policy"
)

// Use §12's Theora marker from the configured branch, not an editable checkout
// or the budget file itself: a missing budget in Theora must still fail.
func attachLineBudget(ctx context.Context, deps *engine.Deps) error {
	head, err := deps.Git.Head(ctx)
	if err != nil {
		return err
	}
	files, err := deps.Git.BaseTreeFiles(ctx, head)
	if err != nil {
		return err
	}
	for _, file := range files {
		if file == "docs/core/REVIEW-PROTOCOL.md" {
			deps.MeasureLines, deps.ReadLineBudget = measureLines, readLineBudget
			deps.TheoraRules = true
			break
		}
	}
	return nil
}

func engineLineBudget(b policy.Budget) engine.LineBudget {
	return engine.LineBudget{CoreLines: b.CoreLines, CorePackageLines: b.CorePackageLines, CmdTheoraLines: b.CmdTheoraLines, CorePackages: b.CorePackages, SQLiteTables: b.SQLiteTables}
}

func measureLines(root string) (engine.LineBudget, error) {
	count, err := policy.MeasureBudget(root)
	value := engineLineBudget(count.Budget)
	value.PackageLines = count.PackageLines
	return value, err
}

func measureDuplicates(root string) ([]engine.Duplicate, error) {
	groups, err := policy.Duplicates(root)
	out := make([]engine.Duplicate, len(groups))
	for i, group := range groups {
		out[i] = engine.Duplicate{Lines: group.Lines, Functions: group.Functions}
	}
	return out, err
}

func readLineBudget(data []byte) (engine.LineBudget, error) {
	budget, err := policy.ParseBudget(data)
	return engineLineBudget(budget), err
}
