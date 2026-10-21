package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// LineBudget is the engine consumer's code-size measurement and limits.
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

type lineBudgetError struct{ reason string }

func (err *lineBudgetError) Error() string { return "line_budget: " + err.reason }
func isLineBudgetError(err error) bool     { var line *lineBudgetError; return errors.As(err, &line) }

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

func (e *Engine) checkLineBudget(ctx context.Context, a *attemptState, path, commit string, merged bool) error {
	if e.deps.MeasureLines == nil {
		return nil
	}
	head, err := e.goalHead(ctx, a.task.GoalID)
	if err != nil {
		return err
	}
	limited, count, err := e.measureAndGrantLines(ctx, a, path, head)
	if err != nil {
		return err
	}
	over := map[string]int{}
	limits := limited.values()
	var parts []string
	for key, value := range count.values() {
		if value > limits[key] {
			over[key] = value - limits[key]
			parts = append(parts, fmt.Sprintf("%s %s/%s", key, lineNumber(value), lineNumber(limits[key])))
		}
	}
	if len(over) > 0 {
		sort.Strings(parts)
		stage := "candidate"
		if merged {
			stage = "merged"
		}
		a.result = map[string]any{"line_budget": lineStop{stage, commit, head, over}}
		return &lineBudgetError{strings.Join(parts, " ")}
	}
	a.budgetFile = ""
	if merged {
		return nil
	}
	dir := filepath.Join(e.deps.ProjectPath, ".theora", "budget")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(limited, "", "  ")
	if err != nil {
		return err
	}
	a.budgetFile = filepath.Join(dir, strconv.FormatInt(a.runID, 10)+".json")
	return os.WriteFile(a.budgetFile, data, 0600)
}

// Record line growth before checking structural limits or committing the budget.
// The measured counts return to the caller that checks them.
func (e *Engine) measureAndGrantLines(ctx context.Context, a *attemptState, path, head string) (limits, count LineBudget, err error) {
	limits, _, err = e.lineLimits(ctx, a.task, head)
	if err != nil {
		return LineBudget{}, LineBudget{}, err
	}
	count, err = e.deps.MeasureLines(path)
	if err != nil {
		return LineBudget{}, LineBudget{}, err
	}
	over := map[string]int{}
	for _, key := range []string{"core_lines", "core_package_lines", "cmd_theora_lines"} {
		if value := count.values()[key] - limits.values()[key]; value > 0 {
			over[key] = value
		}
	}
	if len(over) == 0 {
		return limits, count, nil
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"line_grant": map[string]any{"by": "engine", "reason": "auto", "over": over}}); err != nil {
		return LineBudget{}, LineBudget{}, err
	}
	limits, _, err = e.lineLimits(ctx, a.task, head)
	return limits, count, err
}

func lineNumber(value int) string {
	text := strconv.Itoa(value)
	sign := ""
	if strings.HasPrefix(text, "-") {
		sign, text = "-", text[1:]
	}
	for at := len(text) - 3; at > 0; at -= 3 {
		text = text[:at] + "," + text[at:]
	}
	return sign + text
}

func (e *Engine) checkGateLines(ctx context.Context, a *attemptState, path string, merged bool, compared []string) error {
	commit := a.candidate
	if merged && len(compared) == 2 {
		commit = compared[1]
	}
	return e.checkLineBudget(ctx, a, path, commit, merged)
}

func (e *Engine) failureEvent(ctx context.Context, a *attemptState, cause error) (graph.Event, error) {
	kind := failure(cause)
	event := graph.Event{Kind: graph.AttemptFailed, Failure: kind, MaxAttempts: e.settings().Limits.MaxAttempts, Question: a.question}
	event.LimitReached = a.stage == "implement" && implementRole(a.task.GoalID) == "implementer" && kind == graph.BudgetExhausted && budgetCause(cause) == "limit"
	var err error
	if event.LimitReached {
		event.Reason, err = e.budgetReason(ctx, a)
	}
	var line *lineBudgetError
	if errors.As(cause, &line) {
		event.Reason = line.reason
	}
	return event, err
}

func selectLineEntry(a *attemptState, last store.Run) bool {
	if stop := readLineStop(last); stop != nil {
		a.entry = "gate"
		if stop.Stage == "merged" {
			a.entry, a.restartedMerge = "merge", true
		}
		return true
	}
	if last.Stage == "merge" && last.Failure == graph.LineBudgetExceeded {
		a.entry, a.restartedMerge = "merge", true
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
