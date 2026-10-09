package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

type conflictMarker struct {
	File  string `json:"file"`
	Lines []int  `json:"lines"`
}

// A lone Markdown underline isn't a marker. Report complete groups only.
func conflictLines(content []byte) []int {
	var lines []int
	start, middle := 0, 0
	for i, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch {
		case strings.HasPrefix(line, "<<<<<<< "):
			start, middle = i+1, 0
		case line == "=======" && start != 0:
			middle = i + 1
		case strings.HasPrefix(line, ">>>>>>> ") && start != 0 && middle != 0:
			lines = append(lines, start, middle, i+1)
			start, middle = 0, 0
		}
	}
	return lines
}

// Abort can leave new paths and unrelated edits including copies of markers.
// Discard just those changed paths, before salvage or carry.
func (e *Engine) dropConflictMarkers(ctx context.Context, repo *gitops.Repo, worktree string) error {
	files, err := repo.StageFiles(ctx, worktree)
	if err != nil {
		return err
	}
	for _, file := range files {
		content, err := repo.StagedData(ctx, worktree, file)
		if err != nil {
			return fmt.Errorf("read file after abort %s: %w", file, err)
		}
		if len(conflictLines(content)) == 0 {
			continue
		}
		if err := repo.DropStagedFile(ctx, worktree, file); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) checkConflictMarkers(ctx context.Context, a *attemptState) error {
	repo, err := gitops.Open(ctx, e.deps.ProjectPath, a.branch)
	if err != nil {
		return err
	}
	files, err := repo.StageFiles(ctx, a.worktree)
	if err != nil {
		return err
	}
	var markers []conflictMarker
	for _, file := range files {
		content, err := repo.StagedData(ctx, a.worktree, file)
		if err != nil {
			return fmt.Errorf("read staged file %s: %w", file, err)
		}
		if lines := conflictLines(content); len(lines) != 0 {
			markers = append(markers, conflictMarker{File: file, Lines: lines})
		}
	}
	if len(markers) == 0 {
		return nil
	}
	return e.openConflict(ctx, a, a.base, files, markers)
}
