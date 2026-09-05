package maestro

import "time"

var defaultBackoff = []time.Duration{
	250 * time.Millisecond,
	500 * time.Millisecond,
	time.Second,
}

type restartDecision struct {
	backoff   time.Duration
	exhausted bool
	history   []time.Time
}

type restartPolicy struct {
	window       time.Duration
	stableWindow time.Duration
	backoff      []time.Duration
	failures     []time.Time
}

func newRestartPolicy(window, stableWindow time.Duration, backoff []time.Duration) *restartPolicy {
	return &restartPolicy{
		window:       window,
		stableWindow: stableWindow,
		backoff:      append([]time.Duration(nil), backoff...),
	}
}

func (policy *restartPolicy) recordFailure(now, healthySince time.Time) restartDecision {
	if !healthySince.IsZero() && !now.Before(healthySince.Add(policy.stableWindow)) {
		policy.failures = nil
	}
	cutoff := now.Add(-policy.window)
	firstCurrent := 0
	for firstCurrent < len(policy.failures) && policy.failures[firstCurrent].Before(cutoff) {
		firstCurrent++
	}
	policy.failures = append(policy.failures[firstCurrent:], now)
	history := append([]time.Time(nil), policy.failures...)
	failureCount := len(history)
	if failureCount > len(policy.backoff) {
		return restartDecision{exhausted: true, history: history}
	}
	return restartDecision{backoff: policy.backoff[failureCount-1], history: history}
}
