package flow

import "time"

type failureDecision struct {
	Run        string
	Node       NodeState
	Reason     string
	RetryCount int
	Delay      time.Duration
	Quarantine bool
}

// decideFailure consumes normalized adapter evidence, never provider strings.
// Effect settlement is independent of permission to replay the work.
func decideFailure(c SettleCommand, p RetryPolicy, used int) (failureDecision, error) {
	d := failureDecision{Run: "suspended", Node: NodeParked, RetryCount: used}
	if c.ReplayClass != ReplayUnknown && c.ReplayClass != ReplaySideEffectFree {
		return d, ErrInvalidResult
	}
	if c.EffectState != "settled" && c.EffectState != "unknown" {
		return d, ErrInvalidResult
	}
	switch c.Class {
	case "success", "retryable_failure", "fatal_failure", "parked", "budget_exhausted", "effect_unknown":
	default:
		return d, ErrUnsupportedResult
	}
	if c.EffectState == "unknown" || c.Class == "effect_unknown" {
		d.Reason = "effect_unknown"
		d.Quarantine = true
		return d, nil
	}
	switch c.Class {
	case "success":
		d.Run = "succeeded"
		d.Node = NodeSucceeded
		d.Reason = "result_accepted"
	case "fatal_failure":
		d.Run = "failed"
		d.Node = NodeFailed
		d.Reason = "fatal_failure"
	case "parked", "budget_exhausted":
		d.Reason = c.Class
	case "retryable_failure":
		return decideWorkRetry(c, p, used)
	}
	return d, nil
}

// Retry permission is distinct from effect settlement and semantic outcome.
func decideWorkRetry(c SettleCommand, p RetryPolicy, used int) (failureDecision, error) {
	d := failureDecision{Run: "suspended", Node: NodeParked, RetryCount: used}
	if c.ReplayClass != ReplaySideEffectFree && !c.workContinuation {
		d.Reason = "replay_unsafe"
		return d, nil
	}
	d.Run = "failed"
	if used < p.MaxRetries {
		d.Node = NodePending
		d.RetryCount++
		d.Delay = p.RetryDelay
		d.Reason = "retry_wait"
		return d, nil
	}
	d.Reason = "retry_exhausted"
	if p.OnExhausted == ExhaustedFail {
		d.Node = NodeFailed
	}
	return d, nil
}
