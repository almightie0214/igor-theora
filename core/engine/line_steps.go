package engine

import (
	"context"
	"sort"

	"github.com/almightie0214/igor-theora/core/graph"
)

var lineSteps = map[string]int{"core_lines": 5000, "core_package_lines": 2000, "cmd_theora_lines": 2000}

// LineSteps returns a copy of the fixed growth steps for the console.
func LineSteps() map[string]int {
	result := map[string]int{}
	for key, step := range lineSteps {
		result[key] = step
	}
	return result
}

type lineMeasure struct {
	CoreLines        int    `json:"core_lines"`
	CorePackageLines int    `json:"core_package_lines"`
	CmdTheoraLines   int    `json:"cmd_theora_lines"`
	Package          string `json:"package"`
}

func landingMeasure(b *LineBudget) *lineMeasure {
	if b == nil {
		return nil
	}
	var names []string
	for name := range b.PackageLines {
		names = append(names, name)
	}
	sort.Strings(names)
	name := ""
	for _, n := range names {
		if name == "" || b.PackageLines[n] > b.PackageLines[name] {
			name = n
		}
	}
	return &lineMeasure{b.CoreLines, b.CorePackageLines, b.CmdTheoraLines, name}
}

func (e *Engine) publishLineSteps(ctx context.Context, runID int64, head string) error {
	measures, err := e.deps.Store.UnpublishedLineMeasures(ctx)
	if err != nil || len(measures) == 0 {
		return err
	}
	parents, err := e.deps.Git.FirstParents(ctx, head)
	if err != nil {
		return err
	}
	landed := map[string]bool{}
	for _, commit := range parents {
		landed[commit] = true
	}
	steps, err := e.deps.Store.LineSteps(ctx)
	if err != nil {
		return err
	}
	latest := map[string]int{}
	for _, step := range steps {
		latest[step.Key] = step.To
	}
	for _, m := range measures {
		task := map[string]string{"goal": m.Task.GoalID, "id": m.Task.ID}
		note := map[string]any{"commit": m.Commit, "task": task, "keys": map[string]any{}}
		if !landed[m.Commit] {
			tasks, err := e.deps.Store.Tasks(ctx, m.Task.GoalID)
			if err != nil {
				return err
			}
			if graph.GoalStatus(tasks) != "closed" {
				continue
			}
			note["validation_seq"] = m.EventSeq
		} else {
			keys := map[string]any{}
			for key, step := range lineSteps {
				lines := m.Lines[key]
				to := lines / step * step
				from, ok := latest[key]
				if !ok {
					from = to
				}
				keys[key] = map[string]int{"lines": lines, "from": from, "to": to}
				latest[key] = to
			}
			note["package"], note["keys"] = m.Package, keys
		}
		if err := e.writeNote(ctx, runID, map[string]any{"line_step": note}); err != nil {
			return err
		}
	}
	return nil
}

// A restarted fast path has no in-memory candidate measurement.
func (e *Engine) fastLineMeasure(ctx context.Context, a *attemptState) error {
	if e.deps.MeasureLines == nil || a.lineMeasure != nil {
		return nil
	}
	repo, err := e.goalRepo(ctx, a.task.GoalID)
	if err != nil {
		return err
	}
	path, err := repo.PrepareIntegration(ctx)
	if err != nil {
		return err
	}
	if _, err := repo.Local(ctx, path, "checkout", "--detach", a.candidate); err != nil {
		return err
	}
	count, err := e.deps.MeasureLines(path)
	if err != nil {
		return err
	}
	a.lineMeasure = &count
	return nil
}
