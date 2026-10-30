package main

import (
	"context"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/policy"
)

// Use the integration tree marker so rules and structure observations do not depend on a budget file.
func attachLineBudget(ctx context.Context, deps *engine.Deps) error {
	head, err := deps.Git.IntegrationHead(ctx)
	if err != nil {
		return err
	}
	files, err := deps.Git.BaseTreeFiles(ctx, head)
	if err != nil {
		return err
	}
	for _, file := range files {
		if file == "docs/core/REVIEW-PROTOCOL.md" {
			deps.MeasureLines = measureLines
			deps.TheoraRules = true
			break
		}
	}
	return nil
}

func measureLines(root string) (engine.SourceLines, error) {
	count, err := policy.MeasureSource(root)
	return engine.SourceLines{CoreLines: count.CoreLines, CmdTheoraLines: count.CmdTheoraLines, PackageLines: count.PackageLines}, err
}

func measureDuplicates(root string) ([]engine.Duplicate, error) {
	groups, err := policy.Duplicates(root)
	out := make([]engine.Duplicate, len(groups))
	for i, group := range groups {
		out[i] = engine.Duplicate{Lines: group.Lines, Functions: group.Functions}
	}
	return out, err
}
