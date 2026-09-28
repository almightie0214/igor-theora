package studio

import (
	"testing"
	"time"
)

func quotaFailedCallFixture(t *testing.T) (*Store, CodexDispatchCommand, DispatchEvidence) {
	t.Helper()
	s, c, _ := productionRouteFixture(t)
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := s.beginOAuthDispatch(t.Context(), c, wire)
	if err != nil {
		t.Fatal(err)
	}
	out.Status = 429
	out.OAuth.HTTPError = &CodexHTTPError{Code: "rate_limit_exceeded"}
	if err := s.saveDispatch(t.Context(), out); err != nil {
		t.Fatal(err)
	}
	return s, c, out
}

func TestQuotaExclusionEndsAtLastExhaustedWindowReset(t *testing.T) {
	s, c, out := quotaFailedCallFixture(t)
	now := time.Now()
	q := QuotaObservation{ObservedAt: now, Windows: []QuotaWindow{
		{Name: "primary", UsedPercent: new(100.0), ResetAt: now.Add(time.Hour)},
		{Name: "secondary", UsedPercent: new(100.0), ResetAt: now.Add(2 * time.Hour)},
	}}
	if err := s.recordObservation(t.Context(), "quota_check", out.Dispatch, q); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		after time.Duration
		want  string
	}{
		{0, "quota_unavailable"}, {time.Hour, "quota_unavailable"}, {2 * time.Hour, ""},
	} {
		got, err := s.quotaStatus(t.Context(), c.Run, c.Prepared.Spec.QuotaGroup, now.Add(tc.after))
		if err != nil || got != tc.want {
			t.Fatalf("after=%s status=%q err=%v", tc.after, got, err)
		}
	}
	// Other runs share confirmed exhaustion until reset, never an unbounded error.
	if got, err := s.quotaStatus(t.Context(), "new-run", c.Prepared.Spec.QuotaGroup, now); err != nil || got != "quota_unavailable" {
		t.Fatal("confirmed shared quota bypassed", got, err)
	}
	// After reset, neither another run nor an independent group inherits a breaker.
	for _, tc := range []struct {
		run   AgentRunID
		group string
	}{
		{"new-run", c.Prepared.Spec.QuotaGroup}, {c.Run, "independent-group"},
	} {
		got, err := s.quotaStatus(t.Context(), tc.run, tc.group, now.Add(2*time.Hour))
		if err != nil || got != "" {
			t.Fatal("old failure crossed its scope", got, err)
		}
	}
}
