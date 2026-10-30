package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type LineBudget struct {
	CoreLines        int            `json:"core_lines"`
	CorePackageLines int            `json:"core_package_lines"`
	CmdTheoraLines   int            `json:"cmd_theora_lines"`
	CorePackages     int            `json:"core_packages"`
	SQLiteTables     int            `json:"sqlite_tables"`
	PackageLines     map[string]int `json:"-"`
}

func (b LineBudget) values() map[string]int {
	return map[string]int{"core_lines": b.CoreLines, "core_package_lines": b.CorePackageLines, "cmd_theora_lines": b.CmdTheoraLines, "core_packages": b.CorePackages, "sqlite_tables": b.SQLiteTables}
}

type lineStop struct {
	Stage  string         `json:"stage"`
	Commit string         `json:"commit"`
	Main   string         `json:"main"`
	Over   map[string]int `json:"over"`
}

func (e *Engine) lineGrants(ctx context.Context, task graph.Task) (map[string]int, error) {
	runs, err := e.runsAfterRetry(ctx, task)
	if err != nil {
		return nil, err
	}
	grants := map[string]int{}
	for _, run := range runs {
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			var note struct {
				Grant *struct {
					Over map[string]int `json:"over"`
				} `json:"line_grant"`
			}
			if event.Kind != "note" || json.Unmarshal([]byte(event.Payload), &note) != nil || note.Grant == nil {
				continue
			}
			for key, value := range note.Grant.Over {
				if _, ok := (LineBudget{}).values()[key]; !ok || value <= 0 || value > int(^uint(0)>>1)-grants[key] {
					return nil, fmt.Errorf("invalid line grant %s", key)
				}
				grants[key] += value
			}
		}
	}
	return grants, nil
}

func (e *Engine) lineLimits(ctx context.Context, task graph.Task, head string) (LineBudget, map[string]int, error) {
	data, err := e.deps.Git.FileAt(ctx, head, "theora.budget.json")
	if err != nil {
		return LineBudget{}, nil, err
	}
	budget, err := e.deps.ReadLineBudget(data)
	if err != nil {
		return LineBudget{}, nil, err
	}
	grants, err := e.lineGrants(ctx, task)
	if err != nil {
		return LineBudget{}, nil, err
	}
	values := budget.values()
	for key, value := range grants {
		if value > int(^uint(0)>>1)-values[key] {
			return LineBudget{}, nil, fmt.Errorf("line budget overflow: %s", key)
		}
		values[key] += value
	}
	data, err = json.Marshal(values)
	if err != nil {
		return LineBudget{}, nil, err
	}
	budget, err = e.deps.ReadLineBudget(data)
	return budget, grants, err
}

func (e *Engine) failureEvent(a *attemptState, cause error) graph.Event {
	kind := failure(cause)
	event := graph.Event{Kind: graph.AttemptFailed, Failure: kind, MaxAttempts: e.settings().Limits.MaxAttempts}
	event.LimitReached = a.stage == "implement" && implementRole(a.task.GoalID) == "implementer" && kind == graph.BudgetExhausted && budgetCause(cause) == "limit"
	if event.LimitReached {
		event.Reason = cause.Error()
	}
	return event
}

func selectLineEntry(a *attemptState, last store.Run) bool {
	if stop := readLineStop(last); stop != nil {
		a.entry = "gate"
		if stop.Stage == "merged" {
			a.entry = "merge"
		}
		return true
	}
	if last.Stage == "merge" && last.Failure == graph.LineBudgetExceeded {
		a.entry = "merge"
		return true
	}
	return false
}

func readLineStop(run store.Run) *lineStop {
	var value struct {
		Stop *lineStop `json:"line_budget"`
	}
	if run.Failure != graph.LineBudgetExceeded || json.Unmarshal([]byte(run.Result), &value) != nil {
		return nil
	}
	return value.Stop
}

func (e *Engine) grantedLinesEntry(ctx context.Context, task graph.Task) (*attemptState, error) {
	runs, err := e.runsAfterRetry(ctx, task)
	if err != nil {
		return nil, err
	}
	runs = currentAttemptRuns(runs, task.Attempt)
	if len(runs) == 0 || runs[len(runs)-1].Failure != graph.LineBudgetExceeded {
		return nil, nil
	}
	return e.restartAttempt(ctx, task)
}

func budgetPathChanged(files []string) bool {
	for _, file := range files {
		if strings.EqualFold(filepath.ToSlash(filepath.Clean(strings.ReplaceAll(file, `\`, "/"))), "theora.budget.json") {
			return true
		}
	}
	return false
}

func (e *Engine) checkBudgetCandidate(ctx context.Context, a *attemptState) error {
	if e.deps.ReadLineBudget == nil {
		return nil
	}
	files, err := e.deps.Git.ChangedFiles(ctx, a.base, a.candidate)
	if err != nil {
		return err
	}
	if budgetPathChanged(files) {
		return &agent.RunError{Failure: string(graph.ToolDenied), Cause: fmt.Errorf("theora.budget.json is outside Task scope")}
	}
	return nil
}
