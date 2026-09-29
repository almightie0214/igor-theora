package studio

import "math"

type ExecutionMeterObservation struct {
	Known     uint64
	Value     *uint64
	Unknown   int
	Inclusion string
}

// Cache and reasoning are independent dimensions, often subsets of input or
// output. They are never added again to the parent token total.
type ExecutionUsageObservation struct {
	Input, Output, CacheRead, CacheWrite, Reasoning ExecutionMeterObservation
}

func executionMeterBudget(b BudgetSummary) (*ExecutionUsageObservation, *ExecutionUsageObservation, BudgetSummary) {
	if len(b.InvocationMeters) == 0 {
		return nil, nil, b
	}
	worker, supervisor := b, b
	worker.InvocationMeters, supervisor.InvocationMeters = nil, nil
	for _, meter := range b.InvocationMeters {
		if meter.Purpose == "token_supervision" {
			supervisor.InvocationMeters = append(supervisor.InvocationMeters, meter)
		} else {
			worker.InvocationMeters = append(worker.InvocationMeters, meter)
		}
	}
	input, output, reasoning := b.InvocationMeterTotal("input"), b.InvocationMeterTotal("output"), b.InvocationMeterTotal("reasoning")
	// Native receipt writers never charge these scalar counters. Add their
	// independent non-native charges once; do not charge cached subsets twice.
	b.InputTokens = executionMeterSum(b.InputTokens, &input)
	b.OutputTokens = executionMeterSum(b.OutputTokens, &output)
	baseReasoning := b.KnownReasoningTokens
	if b.ReasoningTokens != nil {
		baseReasoning = *b.ReasoningTokens
	}
	b.KnownReasoningTokens = executionMeterSum(baseReasoning, &reasoning)
	b.ReasoningTokens = nil
	if reasoning.Value != nil && len(b.ReasoningUnsettled) == 0 {
		b.ReasoningTokens = new(b.KnownReasoningTokens)
	}
	unknown := make(map[string]bool)
	for _, id := range append(input.Unknown, output.Unknown...) {
		unknown[id] = true
	}
	for _, id := range b.Unsettled {
		unknown[id] = true
	}
	b.Unsettled = nil
	for id := range unknown {
		b.Unsettled = append(b.Unsettled, id)
	}
	// OAuth reports token usage, not an actual monetary charge. Any native call
	// keeps total currency unknown while the original scalar evidence remains.
	b.CostMicros = nil
	return executionUsage(worker), executionUsage(supervisor), b
}

func executionMeterSum(base uint64, total *InvocationMeterTotal) uint64 {
	if math.MaxUint64-base < total.Known {
		total.Unknown = append(total.Unknown, "aggregate_overflow")
		total.Value = nil
		return base
	}
	return base + total.Known
}

func executionUsage(b BudgetSummary) *ExecutionUsageObservation {
	if len(b.InvocationMeters) == 0 {
		return nil
	}
	return &ExecutionUsageObservation{
		Input: executionMeter(b, "input"), Output: executionMeter(b, "output"),
		CacheRead: executionMeter(b, "cache_read"), CacheWrite: executionMeter(b, "cache_write"), Reasoning: executionMeter(b, "reasoning"),
	}
}

func executionMeter(b BudgetSummary, dimension string) ExecutionMeterObservation {
	total := b.InvocationMeterTotal(dimension)
	out := ExecutionMeterObservation{Known: total.Known, Value: total.Value, Unknown: len(total.Unknown)}
	for _, meter := range b.InvocationMeters {
		measure := invocationMeasure(b.settledInvocationUsage(meter), dimension)
		if measure.Value == nil || measure.Inclusion == "unknown" {
			continue
		}
		if out.Inclusion == "" {
			out.Inclusion = measure.Inclusion
		} else if out.Inclusion != measure.Inclusion {
			out.Inclusion = "mixed"
		}
	}
	return out
}
