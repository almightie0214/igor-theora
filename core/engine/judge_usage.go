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
)

// judgeCall sends one judge invocation unless a 401 stopped judging or the
// monthly cap is reached, then records one judge_usage row, including failures.
func (e *Engine) judgeCall(ctx context.Context, purpose, goal, task string, runID int64, call func(context.Context) (codex.JudgeUsage, error)) error {
	if err := e.judgeAdmit(ctx, goal+"/"+task, runID); err != nil {
		return err
	}
	usage, err := call(ctx)
	e.judgeRecord(ctx, purpose, goal, task, runID, usage, err)
	return err
}

// judgeRecord writes one judge_usage row, including failures, and stops
// judging after a 401.
func (e *Engine) judgeRecord(ctx context.Context, purpose, goal, task string, runID int64, usage codex.JudgeUsage, err error) {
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
	var status *codex.JudgeStatusError
	if errors.As(err, &status) && status.Status == http.StatusUnauthorized {
		e.judgeStop(goal+"/"+task, runID)
	}
}

// judgeReady reports whether a judge is set and, when it reads its toggle and
// key live (§17.43), whether it is on with a key; otherwise calls fail open.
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

func (e *Engine) judgeAdmit(ctx context.Context, task string, runID int64) error {
	e.judgeMu.Lock()
	stopped := e.judgeStopped && e.judgeStoppedKey == e.judgeRevision()
	rekeyed := e.judgeStopped && !stopped
	e.judgeStopped = stopped
	e.judgeMu.Unlock()
	if stopped {
		return errJudgeUnauthorized
	}
	if rekeyed {
		e.deps.Logger.Info("judge restarted after key change", "task", task, "run", runID)
		e.stateMu.Lock()
		e.state.JudgeUnauthorized = nil
		e.writeStateLocked()
		e.stateMu.Unlock()
	}
	settings := e.deps.JudgeSettings
	if settings == nil || settings.MonthlyUSDCap <= 0 {
		return nil
	}
	now := e.deps.Clock.Now().UTC()
	totals, err := e.deps.Store.JudgeTotals(ctx, now)
	if err != nil {
		return fmt.Errorf("read judge cost: %w", err)
	}
	if !settings.Capped(totals.Month.InputTokens) {
		return nil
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
	return errJudgeCap
}

func (e *Engine) judgeStop(task string, runID int64) {
	e.judgeMu.Lock()
	already := e.judgeStopped
	e.judgeStopped, e.judgeStoppedKey = true, e.judgeRevision()
	e.judgeMu.Unlock()
	if already {
		return
	}
	e.deps.Logger.Warn("judge stopped until the key changes", "task", task, "run", runID, "reason", "HTTP 401")
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	at := e.deps.Clock.Now().UTC()
	e.state.JudgeUnauthorized = &at
	e.writeStateLocked()
}
