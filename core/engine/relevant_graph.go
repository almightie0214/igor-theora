package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

func (e *Engine) expandRelevantGraph(ctx context.Context, a *attemptState, candidates []string, pick *relevantPlan) []string {
	if len(pick.pool) == 0 || a.worktree == "" {
		return nil
	}
	data, err := fileio.ReadFile(filepath.Join(a.worktree, "theora.gate.json"))
	var definition config.Gate
	if err == nil {
		definition, err = config.ParseGate(data)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return nil
	}
	g, err := BuildGraph(ctx, a.worktree, e.gateCacheDir("codegraph"), definition, PreparedLinks{}, e.graphBuildOptions())
	if err != nil {
		return nil
	}
	present := make(map[string]bool, len(candidates))
	for _, file := range candidates {
		present[file] = true
	}
	var expanded []string
	for _, neighbor := range codegraph.NeighborFiles(g, pick.pool, 1) {
		if !present[neighbor.File] || slices.Contains(pick.pool, neighbor.File) {
			continue
		}
		expanded = append(expanded, neighbor.File)
		if len(expanded) == 20 {
			break
		}
	}
	pick.pool = append(pick.pool, expanded...)
	pick.named, pick.judge, pick.limit = len(pick.pool), len(pick.pool) > 20, 20
	if pick.judge {
		pick.limit = 5
	}
	return expanded
}
