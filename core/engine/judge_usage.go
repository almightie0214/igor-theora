package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// Fail-open reasons that send no judge request (§12.9).
var (
	errJudgeCap          = errors.New("judge_cap")
	errJudgeUnauthorized = errors.New("judge_unauthorized")
	// Switched off or no key (§12.9): the call is skipped silently, with no row and no WARN.
	ErrJudgeOff = errors.New("judge_off")
)

// No usage row when admit skips the call or the call returns ErrJudgeOff; every other result, including failure, records one.
func (e *Engine) judgeCall(ctx context.Context, purpose, goal, task string, runID int64, call func(context.Context) (codex.JudgeUsage, error)) error {
	key, err := e.judgeAdmit(ctx, goal+"/"+task, runID)
	if err != nil {
		return err
	}
	usage, err := call(ctx)
	if !errors.Is(err, ErrJudgeOff) {
		e.judgeRecord(ctx, purpose, goal, task, runID, key, usage, err)
	}
	return err
}

// Records the row even on failure; a 401 stops judging for the key the request reports, else the admitted key.
func (e *Engine) judgeRecord(ctx context.Context, purpose, goal, task string, runID int64, key string, usage codex.JudgeUsage, err error) {
	row := store.JudgeUsage{At: e.deps.Clock.Now(), Purpose: purpose, GoalID: goal, TaskID: task, RunID: runID,
		Requests: int64(usage.Requests), InputTokens: int64(usage.InputTokens)}
	if e.deps.JudgeSettings != nil {
		row.Model = e.deps.JudgeSettings.Model
	}
	if err != nil {
		row.Error = err.Error()
	}
	// Spent tokens are recorded even when the engine is stopping.
	if werr := e.deps.Store.AddJudgeUsage(context.WithoutCancel(ctx), row); werr != nil {
		e.deps.Logger.Warn("judge usage write failed", "task", goal+"/"+task, "run", runID, "reason", werr.Error())
	}
	// The request's own key revision, when the judge reports it, wins over the admitted one.
	var keyed interface{ KeyRevision() string }
	if errors.As(err, &keyed) {
		key = keyed.KeyRevision()
	}
	var status *codex.JudgeStatusError
	if errors.As(err, &status) && status.Status == http.StatusUnauthorized {
		e.judgeStop(goal+"/"+task, runID, key)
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

// Identifies the current key without exposing it; empty when the judge does not read its key live.
func (e *Engine) judgeRevision() string {
	if live, ok := e.deps.Judge.(interface{ Revision() string }); ok {
		return live.Revision()
	}
	return ""
}

// judgeMu is held across the run.state write so a stop and a key change cannot reorder.
func (e *Engine) judgeAdmit(ctx context.Context, task string, runID int64) (string, error) {
	if !e.judgeReady() {
		return "", ErrJudgeOff
	}
	e.judgeMu.Lock()
	key := e.judgeRevision()
	if e.judgeStopped && e.judgeStoppedKey == key {
		e.judgeMu.Unlock()
		return key, errJudgeUnauthorized
	}
	if e.judgeStopped {
		e.judgeStopped = false
		e.deps.Logger.Info("judge restarted after key change", "task", task, "run", runID)
		e.stateMu.Lock()
		e.state.JudgeUnauthorized = nil
		e.writeStateLocked()
		e.stateMu.Unlock()
	}
	e.judgeMu.Unlock()
	settings := e.deps.JudgeSettings
	if settings == nil || settings.MonthlyUSDCap <= 0 {
		return key, nil
	}
	now := e.deps.Clock.Now().UTC()
	totals, err := e.deps.Store.JudgeTotals(ctx, now)
	if err != nil {
		return key, fmt.Errorf("read judge cost: %w", err)
	}
	if !settings.Capped(totals.Month.InputTokens) {
		return key, nil
	}
	month := now.Format("2006-01")
	e.judgeMu.Lock()
	first := e.judgeCapMonth != month
	e.judgeCapMonth = month
	e.judgeMu.Unlock()
	if first {
		e.deps.Logger.Warn("judge monthly cap reached", "task", task, "run", runID, "reason", errJudgeCap.Error(), "month", month,
			"estimated_usd", settings.Cost(totals.Month.InputTokens), "cap_usd", settings.MonthlyUSDCap)
	}
	return key, errJudgeCap
}

// A 401 stops judging only for the key the request was sent with (§12.9).
// A late 401 after the key changed is ignored; a 401 for the current key replaces a stop left by an earlier key.
func (e *Engine) judgeStop(task string, runID int64, key string) {
	e.judgeMu.Lock()
	defer e.judgeMu.Unlock()
	if key != e.judgeRevision() || e.judgeStopped && e.judgeStoppedKey == key {
		return
	}
	e.judgeStopped, e.judgeStoppedKey = true, key
	e.deps.Logger.Warn("judge stopped until the key changes", "task", task, "run", runID, "reason", "HTTP 401")
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	at := e.deps.Clock.Now().UTC()
	e.state.JudgeUnauthorized = &at
	e.writeStateLocked()
}
