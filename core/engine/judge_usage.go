package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

// Fail-open reasons that send no judge request (§12.9).
var (
	errJudgeCap          = errors.New("judge_cap")
	errJudgeUnauthorized = errors.New("judge_unauthorized")
	// Switched off or no key (§12.9): the call is skipped silently, with no row and no WARN.
	ErrJudgeOff = errors.New("judge_off")
)

// The transmission owner exposes cost data only after the call, including a failed central write.
type judgeSpending interface {
	JudgeSpend() *store.JudgeSpend
}

// No usage row when admit skips the call or the call returns ErrJudgeOff; every other result, including failure, records one.
func (e *Engine) judgeCall(ctx context.Context, purpose, goal, task string, runID int64, call func(context.Context, Judge, *config.Judge) (codex.JudgeUsage, error)) error {
	judge, settings := e.deps.Judge, (*config.Judge)(nil)
	if live, ok := judge.(interface{ Snapshot() (Judge, *config.Judge) }); ok {
		judge, settings = live.Snapshot()
	}
	key, err := e.judgeAdmit(ctx, judge, settings, purpose, goal+"/"+task, runID)
	if err != nil {
		return err
	}
	usage, err := call(ctx, judge, settings)
	if !errors.Is(err, ErrJudgeOff) {
		var spend *store.JudgeSpend
		if source, ok := judge.(judgeSpending); ok {
			spend = source.JudgeSpend()
		}
		e.judgeRecord(ctx, settings, purpose, goal, task, runID, key, usage, spend, err)
	}
	return err
}

// Records the row even on failure; a 401 stops judging for the key the request reports, else the admitted key.
func (e *Engine) judgeRecord(ctx context.Context, settings *config.Judge, purpose, goal, task string, runID int64, key string, usage codex.JudgeUsage, spend *store.JudgeSpend, err error) {
	row := store.JudgeUsage{At: e.deps.Clock.Now(), Purpose: purpose, GoalID: goal, TaskID: task, RunID: runID,
		Requests: int64(usage.Requests), InputTokens: int64(usage.InputTokens), OutputTokens: int64(usage.OutputTokens), Spend: spend}
	if settings != nil {
		row.Model = settings.ModelID()
	}
	if err != nil {
		row.Error = err.Error()
	}
	// Spent tokens are recorded even when the engine is stopping.
	if werr := e.deps.Store.AddJudgeUsage(context.WithoutCancel(ctx), row); werr != nil {
		e.deps.Logger.Warn("judge usage write failed", "task", goal+"/"+task, "run", runID, "reason", werr.Error())
	}
	e.addJudgeCall(ctx, settings, purpose, goal, task, runID, usage, err)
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

// A judge call is one usage row: purpose is the stage and Jev cost is the estimate.
func (e *Engine) addJudgeCall(ctx context.Context, settings *config.Judge, purpose, goal, task string, runID int64, usage codex.JudgeUsage, err error) {
	call := store.JudgeCall{At: e.deps.Clock.Now(), Purpose: purpose, GoalID: goal, TaskID: task, RunID: runID,
		Input: int64(usage.InputTokens), Output: int64(usage.OutputTokens)}
	if settings != nil {
		call.Provider, call.Model = settings.Provider, settings.Model
		if settings.IsJev() {
			cost := settings.Cost(int64(usage.InputTokens))
			call.EstimatedUSD = &cost
		}
	}
	if err != nil {
		call.Status = "failed"
	}
	if werr := e.deps.Store.AddJudgeCall(context.WithoutCancel(ctx), call); werr != nil {
		e.deps.Logger.Warn("judge usage row failed", "task", goal+"/"+task, "run", runID, "reason", werr.Error())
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

// judgeMu is held across the run.state write so a stop and a key change cannot reorder.
func (e *Engine) judgeAdmit(ctx context.Context, judge Judge, settings *config.Judge, purpose, task string, runID int64) (string, error) {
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
	e.judgeMu.Lock()
	if e.judgeStopped && e.judgeStoppedKey == key {
		e.judgeMu.Unlock()
		return key, errJudgeUnauthorized
	}
	if e.judgeStopped && key == judgeRevision(e.deps.Judge) {
		e.judgeStopped = false
		e.deps.Logger.Info("judge restarted after key change", "task", task, "run", runID)
		e.stateMu.Lock()
		e.state.JudgeUnauthorized = nil
		e.writeStateLocked()
		e.stateMu.Unlock()
	}
	e.judgeMu.Unlock()
	// PC spending is admitted at transmission, not from this project's audit totals.
	if _, ok := judge.(judgeSpending); ok {
		return key, nil
	}
	return key, e.judgeMonthlyCap(ctx, settings, task, runID)
}

func (e *Engine) judgeMonthlyCap(ctx context.Context, settings *config.Judge, task string, runID int64) error {
	if settings == nil || !settings.IsJev() || settings.MonthlyUSDCap <= 0 {
		return nil
	}
	now := e.deps.Clock.Now().UTC()
	totals, err := e.deps.Store.JudgeTotals(ctx, now)
	if err != nil {
		return fmt.Errorf("read judge cost: %w", err)
	}
	if !settings.Capped(totals.Month.TypeSafeInputTokens) {
		return nil
	}
	month := now.Format("2006-01")
	e.judgeMu.Lock()
	first := e.judgeCapMonth != month
	e.judgeCapMonth = month
	e.judgeMu.Unlock()
	if first {
		e.deps.Logger.Warn("judge monthly cap reached", "task", task, "run", runID, "reason", errJudgeCap.Error(), "month", month,
			"estimated_usd", settings.Cost(totals.Month.TypeSafeInputTokens), "cap_usd", settings.MonthlyUSDCap)
	}
	return errJudgeCap
}

// A 401 stops judging only for the key the request was sent with (§12.9).
// A late 401 after the key changed is ignored; a 401 for the current key replaces a stop left by an earlier key.
func (e *Engine) judgeStop(task string, runID int64, key string) {
	e.judgeMu.Lock()
	defer e.judgeMu.Unlock()
	if key != judgeRevision(e.deps.Judge) || e.judgeStopped && e.judgeStoppedKey == key {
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
