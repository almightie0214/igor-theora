package studio

// decideFinal consumes execution and settlement observations before publication.
// Deadline wins the outcome label, but never clears settlement/usage/effect
// uncertainty. Settlement failure otherwise interrupts even a valid submission.
// Checkpoint lineage describes work; Step 0 remains a separate Run observation.
func (b *loopBudget) decideFinal(r *LoopResult, elapsed uint64) {
	s := &b.summary
	effectUnknown := r.Outcome == string(EffectUnknown) || len(s.UnsettledEffects) != 0
	if reached(s.Limits.WallMilliseconds, elapsed) {
		b.exhaust(r, "time_limit")
	} else if len(s.SettlementUnsettled) != 0 && r.Outcome != "budget_exhausted" {
		r.Outcome = "interrupted"
	}
	if r.Outcome != "completed" {
		r.Output = nil
	}
	s.WallMilliseconds = elapsed
	s.Resumable = r.Outcome == "budget_exhausted" && !effectUnknown && len(s.Unsettled) == 0 && len(s.SettlementUnsettled) == 0 && !b.cappedMeterUnknown()
	if r.Progress.Step > 0 || s.Checkpoint.ContextView == "" {
		s.Checkpoint = r.Progress
		s.CheckpointRun = r.Run
	}
	if r.Output != nil {
		s.RemainingWork = ""
	}
	s.MeterStatus = UsageMeterRevision
	r.Budget = s
}
