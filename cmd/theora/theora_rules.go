package main

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/policy"
)

// The integration tree's go.mod names the repository, so rules and structure observations do not follow a document.
func attachTheoraRules(ctx context.Context, deps *engine.Deps) error {
	head, err := deps.Git.IntegrationHead(ctx)
	if err != nil {
		return err
	}
	data, err := deps.Git.FileAt(ctx, head, "go.mod")
	if errors.Is(err, gitops.ErrFileNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if config.IsTheoraModule(data) {
		deps.MeasureLines = measureLines
		deps.TheoraRules = true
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
