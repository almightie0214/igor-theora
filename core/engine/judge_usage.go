package engine

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

// Fail-open reasons that send no judge request (§12.9).
var (
	errJudgeUnauthorized = errors.New("judge_unauthorized")
	// Switched off or no key (§12.9): the call is skipped silently, with no row and no WARN.
	ErrJudgeOff = errors.New("judge_off")
)

// Admission skips and ErrJudgeOff create no rows; otherwise each reported request is recorded.
func (e *Engine) judgeCall(ctx context.Context, purpose, goal, task string, runID int64, call func(context.Context, Judge, *config.Judge) ([]codex.RequestUsage, error)) error {
	judge, settings := e.deps.Judge, (*config.Judge)(nil)
	if live, ok := judge.(interface{ Snapshot() (Judge, *config.Judge) }); ok {
		judge, settings = live.Snapshot()
	}
	key, err := e.judgeAdmit(judge, purpose, goal+"/"+task, runID)
	if err != nil {
		return err
	}
	usage, err := call(ctx, judge, settings)
	if !errors.Is(err, ErrJudgeOff) {
		e.judgeRecord(ctx, settings, purpose, goal, task, runID, key, usage, err)
	}
	return err
}

// Records the row even on failure; a 401 stops judging for the key the request reports, else the admitted key.
func (e *Engine) judgeRecord(ctx context.Context, settings *config.Judge, purpose, goal, task string, runID int64, key string, usage []codex.RequestUsage, err error) {
	call := store.JudgeCall{At: e.deps.Clock.Now(), Purpose: purpose, GoalID: goal, TaskID: task, RunID: runID}
	var cost func(int64) float64
	if settings != nil {
		call.Provider, _, _ = strings.Cut(settings.ModelID(), ":")
		if settings.IsJev() {
			cost = settings.Cost
		}
	}
	for _, row := range JudgeRows(call, usage, cost) {
		e.recordJudgeUsage(ctx, row)
	}
	// The request's own key revision, when the judge reports it, wins over the admitted one.
	var keyed interface{ KeyRevision() string }
	if errors.As(err, &keyed) {
		key = keyed.KeyRevision()
	}
	var status *codex.JudgeStatusError
	var rejected *codex.ErrProviderRejected
	if errors.As(err, &status) && status.Status == http.StatusUnauthorized || errors.As(err, &rejected) && rejected.Status == http.StatusUnauthorized {
		e.judgeStop(goal+"/"+task, runID, key)
	}
}

// JudgeRows preserves each request's reported values independently of the enclosing call's result.
func JudgeRows(common store.JudgeCall, items []codex.RequestUsage, cost func(int64) float64) []store.JudgeCall {
	rows := make([]store.JudgeCall, 0, len(items))
	for _, item := range items {
		row := common
		row.Model, row.Status = item.Model, ""
		row.Input, row.Output, row.EstimatedUSD = nil, nil, nil
		if item.Usage.Known.Input {
			input := int64(item.Usage.Input)
			row.Input = &input
			if cost != nil {
				usd := cost(input)
				row.EstimatedUSD = &usd
			}
		}
		if item.Usage.Known.Output {
			output := int64(item.Usage.Output)
			row.Output = &output
		}
		if item.Failed {
			row.Status = "failed"
		}
		rows = append(rows, row)
	}
	return rows
}

func (e *Engine) recordJudgeUsage(ctx context.Context, call store.JudgeCall) {
	if werr := e.deps.Store.AddJudgeCall(context.WithoutCancel(ctx), call); werr != nil {
		e.deps.Logger.Warn("judge usage row failed", "task", call.GoalID+"/"+call.TaskID, "run", call.RunID, "reason", werr.Error())
	}
}

// When the judge reads its toggle and key live, it must be on with a key or calls fail open (§12.9).
func (e *Engine) judgeReady() bool {
	if e.deps.Judge == nil {
		return false
	}
	live, ok := e.deps.Judge.(interface{ Ready() bool })
	return !ok || live.Ready()
}

// Identifies settings and credentials without exposing them.
func judgeRevision(judge Judge) string {
	if live, ok := judge.(interface{ Revision() string }); ok {
		return live.Revision()
	}
	return ""
}

// judge.mu is held across the run.state write so a stop and a key change cannot reorder.
func (e *Engine) judgeAdmit(judge Judge, purpose, task string, runID int64) (string, error) {
	if judge == nil {
		return "", ErrJudgeOff
	}
	if live, ok := judge.(interface{ Ready() bool }); ok && !live.Ready() {
		return "", ErrJudgeOff
	}
	if live, ok := judge.(interface{ Supports(string) bool }); ok && !live.Supports(purpose) {
		return "", ErrJudgeOff
	}
	key := judgeRevision(judge)
	e.judge.mu.Lock()
	if e.judge.stopped && e.judge.stoppedKey == key {
		e.judge.mu.Unlock()
		return key, errJudgeUnauthorized
	}
	if e.judge.stopped && key == judgeRevision(e.deps.Judge) {
		e.judge.stopped = false
		e.deps.Logger.Info("judge restarted after key change", "task", task, "run", runID)
		e.snapshot.mu.Lock()
		e.snapshot.state.JudgeUnauthorized = nil
		e.writeStateLocked()
		e.snapshot.mu.Unlock()
	}
	e.judge.mu.Unlock()
	return key, nil
}

// A 401 stops judging only for the key the request was sent with (§12.9).
// A late 401 after the key changed is ignored; a 401 for the current key replaces a stop left by an earlier key.
func (e *Engine) judgeStop(task string, runID int64, key string) {
	e.judge.mu.Lock()
	defer e.judge.mu.Unlock()
	if key != judgeRevision(e.deps.Judge) || e.judge.stopped && e.judge.stoppedKey == key {
		return
	}
	e.judge.stopped, e.judge.stoppedKey = true, key
	e.deps.Logger.Warn("judge stopped until the key changes", "task", task, "run", runID, "reason", "HTTP 401")
	e.snapshot.mu.Lock()
	defer e.snapshot.mu.Unlock()
	at := e.deps.Clock.Now().UTC()
	e.snapshot.state.JudgeUnauthorized = &at
	e.writeStateLocked()
}
