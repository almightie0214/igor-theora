package studio

import (
	"context"
	"math"
	"time"
)

// BudgetSummary retains immutable limits, charged usage and unresolved dispatches.
// Resumable requires a new authorized Run; it never permits replay of this loop.
type BudgetSummary struct {
	TokenAssessment       string                   `json:",omitempty"`
	SettlementActions     []SettlementAction       `json:",omitempty"`
	InvocationSettlements []InvocationMeterReceipt `json:",omitempty"`
	InvocationMeters      []InvocationMeterReceipt `json:",omitempty"`
	SettlementUnsettled   []string
	CheckpointRun         AgentRunID
	StartedAt             time.Time
	CostNanoUSD           uint64
	KnownReasoningTokens  uint64
	CostUnsettled         []string
	ReasoningUnsettled    []string
	ReasoningTokens       *uint64
	CostMicros            *uint64
	Identity              string
	ApprovalReference     string
	UnsettledEffects      []string
	MeterStatus           string
	Limits                BudgetSnapshot
	Steps                 uint64
	InputTokens           uint64
	OutputTokens          uint64
	WallMilliseconds      uint64
	Unsettled             []string
	Reason                string
	Resumable             bool
	RemainingWork         string
	Checkpoint            ProgressCheckpoint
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

func (b *loopBudget) exhaust(r *LoopResult, reason string) {
	r.Outcome = "budget_exhausted"
	b.summary.Reason = reason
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
