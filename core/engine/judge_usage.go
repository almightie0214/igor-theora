package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// Fail-open reasons that send no judge request (§17.35-3).
var (
	errJudgeCap          = errors.New("judge_cap")
	errJudgeUnauthorized = errors.New("judge_unauthorized")
	// ErrJudgeOff is a judge that is switched off or has no key (§17.44): the
	// call is skipped silently, with no row and no WARN.
	ErrJudgeOff = errors.New("judge_off")
)

// judgeCall sends one judge invocation unless judging is off, a 401 stopped it
// or the monthly cap is reached, then records one judge_usage row, including failures.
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

// judgeRecord writes one judge_usage row, including failures, and stops
// judging with the key revision the request was admitted with after a 401.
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

// judgeReady reports whether a judge is set and, when it reads its toggle and
// key live (§17.44), whether it is on with a key; otherwise calls fail open.
func (e *Engine) judgeReady() bool {
	if e.deps.Judge == nil {
		return false
	}
	live, ok := e.deps.Judge.(interface{ Ready() bool })
	return !ok || live.Ready()
}

// judgeRevision identifies the current key without exposing it; "" when the
// judge does not read its key live.
func (e *Engine) judgeRevision() string {
	if live, ok := e.deps.Judge.(interface{ Revision() string }); ok {
		return live.Revision()
	}
	return ""
}

// judgeAdmit returns the key revision a request is sent with. judgeMu is held
// across the run.state write so a stop and a key change cannot reorder.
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

// judgeStop stops judging after a 401 for the key the request was sent with;
// a 401 that arrives after the key changed is ignored, and a 401 for the
// current key replaces a stop left by an earlier key.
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
