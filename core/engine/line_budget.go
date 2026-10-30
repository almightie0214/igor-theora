package engine

import (
	"context"
	"encoding/json"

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

type lineStop struct {
	Stage  string         `json:"stage"`
	Commit string         `json:"commit"`
	Main   string         `json:"main"`
	Over   map[string]int `json:"over"`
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
