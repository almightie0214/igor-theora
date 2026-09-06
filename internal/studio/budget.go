package studio

import (
	"context"
	"math"
	"time"
)

// BudgetSummary retains immutable limits, charged usage and unresolved dispatches.
// Resumable requires a new authorized Run; it never permits replay of this loop.
type BudgetSummary struct {
	SettlementUnsettled  []string
	CheckpointRun        AgentRunID
	StartedAt            time.Time
	CostNanoUSD          uint64
	KnownReasoningTokens uint64
	CostUnsettled        []string
	ReasoningUnsettled   []string
	ReasoningTokens      *uint64
	CostMicros           *uint64
	Identity             string
	ApprovalReference    string
	UnsettledEffects     []string
	MeterStatus          string
	Limits               BudgetSnapshot
	Steps                uint64
	InputTokens          uint64
	OutputTokens         uint64
	WallMilliseconds     uint64
	Unsettled            []string
	Reason               string
	Resumable            bool
	RemainingWork        string
	Checkpoint           ProgressCheckpoint
}

type loopBudget struct {
	summary BudgetSummary
	started time.Time
}

func saturatedAdd(a, b uint64) uint64 {
	if math.MaxUint64-a < b {
		return math.MaxUint64
	}
	return a + b
}
func reached(limit *BudgetLimit, used uint64) bool { return limit != nil && used >= limit.Value }

func (b *loopBudget) elapsed() uint64 {
	duration := time.Since(b.started)
	if duration < 0 {
		return math.MaxUint64
	}
	milliseconds := uint64(duration / time.Millisecond)
	if duration%time.Millisecond != 0 {
		milliseconds++
	}
	return saturatedAdd(b.summary.WallMilliseconds, milliseconds)
}

func (b *loopBudget) stop(input ChatInput) string {
	s := b.summary
	limits := s.Limits
	if len(s.Unsettled) > 0 {
		return "usage_unsettled"
	}
	if reached(limits.MaxSteps, s.Steps) {
		return "step_limit"
	}
	if reached(limits.WallMilliseconds, b.elapsed()) {
		return "time_limit"
	}
	if reached(limits.InputTokens, s.InputTokens) || reached(limits.OutputTokens, s.OutputTokens) {
		return "token_limit"
	}
	if reason := b.meterStop(input); reason != "" {
		return reason
	}
	body, err := EncodeChat(input)
	if err == nil && limits.InputTokens != nil && saturatedAdd(uint64(len(body)), inputFramingReserveTokens) > limits.InputTokens.Value-s.InputTokens {
		return "token_limit"
	}
	if limits.OutputTokens != nil && uint64(input.MaxOutputTokens) > limits.OutputTokens.Value-s.OutputTokens {
		return "token_limit"
	}
	return ""
}

func (b *loopBudget) exhaust(r *LoopResult, reason string) {
	r.Outcome = "budget_exhausted"
	b.summary.Reason = reason
	b.summary.MeterStatus = UsageMeterRevision
	b.summary.Resumable = len(b.summary.Unsettled) == 0 && len(b.summary.UnsettledEffects) == 0 && len(b.summary.SettlementUnsettled) == 0 && !b.cappedMeterUnknown()
	if r.Progress.Step > 0 {
		b.summary.Checkpoint = r.Progress
		b.summary.CheckpointRun = r.Run
	}
}

// executionContext covers composition, selection, HTTP and Tool execution. It
// does not bound receipt settlement, which must drain after cancellation.
func (b *loopBudget) executionContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if limit := b.summary.Limits.WallMilliseconds; limit != nil {
		elapsed := b.elapsed()
		remaining := uint64(0)
		if elapsed < limit.Value {
			remaining = limit.Value - elapsed
		}
		if remaining <= uint64(math.MaxInt64/int64(time.Millisecond)) {
			return context.WithTimeout(ctx, time.Duration(remaining)*time.Millisecond)
		}
	}
	return context.WithCancel(ctx)
}

func (b *loopBudget) afterDispatch(e DispatchEvidence, err error, r *LoopResult) bool {
	b.observe(e)
	if err != nil && len(b.summary.Unsettled) == 0 {
		b.summary.SettlementUnsettled = append(b.summary.SettlementUnsettled, "http-settlement")
	}
	if reached(b.summary.Limits.WallMilliseconds, b.elapsed()) {
		b.exhaust(r, "time_limit")
		return true
	}
	if reason := b.meterExceeded(); reason != "" {
		b.exhaust(r, reason)
		return true
	}
	if b.cappedMeterUnknown() {
		b.exhaust(r, "usage_unsettled")
		return true
	}
	if err != nil {
		r.Outcome = "interrupted"
		return true
	}
	if reason := b.incompleteBudgetReason(e.Output.Outcome); reason != "" {
		b.exhaust(r, reason)
		return true
	}
	if e.Output.Outcome != Completed {
		r.Outcome = string(e.Output.Outcome)
		return true
	}
	return false
}

func (b *loopBudget) observe(e DispatchEvidence) {
	if e.Output.ResponseID == "" || e.Output.Outcome == EffectUnknown || e.Output.Outcome == ProtocolUnknown {
		b.summary.ReasoningTokens = nil
		b.summary.CostMicros = nil
		return
	}
	b.summary.InputTokens = saturatedAdd(b.summary.InputTokens, uint64(e.Output.Usage.InputTokens))
	b.summary.OutputTokens = saturatedAdd(b.summary.OutputTokens, uint64(e.Output.Usage.OutputTokens))
	if len(b.summary.Unsettled) > 0 {
		b.observeMeters(e)
	}
	b.summary.Unsettled = nil
}
