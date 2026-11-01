package main

import (
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestQuotaAnalysis(t *testing.T) {
	t.Run("observation_pairs", checkQuotaPairs)
	t.Run("cycle_start", checkQuotaCycles)
	t.Run("account_window_scope", checkQuotaScope)
	t.Run("sum_ratio", checkQuotaRatio)
	t.Run("http_relations", checkQuotaHTTP)
}

func quotaAnalysisQuery() (usageQuery, time.Time) {
	at, _ := time.Parse(time.RFC3339, analysisAt)
	return usageQuery{UsageRollupQuery: store.UsageRollupQuery{From: new(at.Add(-time.Hour)), To: new(at.Add(4 * time.Hour))}}, at
}

func quotaObservation(seq int64, at time.Time, used float64, reset time.Time) store.QuotaObservation {
	return store.QuotaObservation{Seq: seq, At: at, AccountKey: "codex-auth", Kind: "merge", Windows: []store.QuotaWindow{{Label: "5h", UsedPercent: used, ResetsAt: reset}}}
}

func quotaTokenAggregate(value int64, known bool) store.UsageAggregate {
	m := store.UsageMeasure{Recorded: value}
	if known {
		m.Confirmed, m.ConfirmedN = value, 1
	} else {
		m.MissingN = 1
	}
	return store.UsageAggregate{Tokens: map[string]store.UsageMeasure{"input_output": m}, Cache: store.CacheRateTotals{Total: 1}}
}

func checkQuotaPairs(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		delta        *float64
	}{
		{"normal", "", new(10.0)}, {"repeat", "", new(0.0)},
		{"changed_reset", "reset_boundary", nil}, {"past_reset", "reset_boundary", nil},
		{"unknown_reset", "reset_unknown", nil}, {"decrease", "decrease", nil},
		{"error", "observation_error", nil}, {"disappeared", "disappeared", nil},
		{"same_at", "same_at", nil}, {"lower_overlap", "partial_period", nil},
		{"upper_overlap", "partial_period", nil}, {"merge_omission", "", new(10.0)},
		{"unconfirmed", "tokens_unconfirmed", new(10.0)}, {"zero", "zero_tokens", new(10.0)},
		{"partial", "partial_sources", new(10.0)}, {"scope_unknown", "token_scope_unknown", new(10.0)},
		{"negative_percent", "invalid_percent", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, at := quotaAnalysisQuery()
			a := quotaObservation(1, at, 20, at.Add(3*time.Hour))
			b := quotaObservation(3, at.Add(time.Hour), 30, a.Windows[0].ResetsAt)
			middle := quotaPairChanges(tc.name, &q, &a, &b)
			observations := append([]store.QuotaObservation{b}, middle...)
			observations = append(observations, a)
			r := usageQuotaRelations(observations, q, at.Add(2*time.Hour))
			value := int64(100)
			if tc.name == "zero" {
				value = 0
			}
			sample := store.UsageSample{At: b.At, Account: new(a.AccountKey)}
			if tc.name == "scope_unknown" {
				sample.Account = nil
			}
			usageQuotaVisit(r, sample, quotaTokenAggregate(value, tc.name != "unconfirmed"))
			usageQuotaFinish(r, tc.name == "partial")
			compareEqual(t, len(r), 1)
			compareEqual(t, len(r[0].Intervals), 1)
			i := r[0].Intervals[0]
			compareEqual(t, i.Reason, tc.reason)
			compareEqual(t, i.Delta, tc.delta)
			if tc.reason == "" {
				compareEqual(t, []any{i.Ratio, r[0].Ratio, r[0].Count, r[0].Tokens}, []any{new(*tc.delta / 100), new(*tc.delta / 100), 1, int64(100)})
			} else if i.Ratio != nil || r[0].Ratio != nil {
				t.Fatal("excluded interval acquired a ratio", r)
			}
		})
	}
}

func quotaPairChanges(name string, q *usageQuery, a, b *store.QuotaObservation) []store.QuotaObservation {
	middle := []store.QuotaObservation{}
	switch name {
	case "repeat":
		b.Windows[0].UsedPercent = 20
	case "changed_reset":
		b.Windows[0].ResetsAt = a.At.Add(5 * time.Hour)
	case "past_reset":
		a.Windows[0].ResetsAt, b.Windows[0].ResetsAt = b.At, b.At
	case "unknown_reset":
		a.Windows[0].ResetsAt = time.Time{}
	case "decrease":
		b.Windows[0].UsedPercent = 10
	case "error":
		middle = append(middle, store.QuotaObservation{Seq: 2, At: a.At.Add(time.Minute), AccountKey: a.AccountKey, Kind: "error"})
	case "disappeared":
		middle = append(middle, store.QuotaObservation{Seq: 2, At: a.At.Add(time.Minute), AccountKey: a.AccountKey, Kind: "replace"})
	case "merge_omission":
		middle = append(middle, store.QuotaObservation{Seq: 2, At: a.At.Add(time.Minute), AccountKey: a.AccountKey, Kind: "merge"})
	case "same_at":
		b.At = a.At
	case "lower_overlap":
		q.From = new(a.At.Add(time.Minute))
	case "upper_overlap":
		q.To = new(b.At)
	case "negative_percent":
		b.Windows[0].UsedPercent = -1
	}
	return middle
}

func checkQuotaCycles(t *testing.T) {
	q, at := quotaAnalysisQuery()
	a := quotaObservation(1, at.Add(-2*time.Hour), 90, at)
	b := quotaObservation(2, at, 5, at.Add(3*time.Hour))
	c := quotaObservation(3, at.Add(time.Hour), 10, b.Windows[0].ResetsAt)
	for _, tc := range []struct {
		name         string
		observations []store.QuotaObservation
		reason       string
		start        *time.Time
	}{
		{"identified", []store.QuotaObservation{a, b, c}, "", new(a.Windows[0].ResetsAt)},
		{"first_observation_is_not_start", []store.QuotaObservation{b, c}, "start_unknown", nil},
		{"early_reset_change", []store.QuotaObservation{quotaObservation(1, a.At, 90, at.Add(time.Minute)), b, c}, "start_unknown", nil},
		{"late_reset_observation", []store.QuotaObservation{quotaObservation(1, a.At, 90, at.Add(-time.Hour)), b, c}, "start_unknown", nil},
		{"failure", []store.QuotaObservation{a, b, {Seq: 3, At: c.At, AccountKey: b.AccountKey, Kind: "error"}}, "observation_error", nil},
		{"reset_unknown", []store.QuotaObservation{quotaObservation(1, at, 0, time.Time{})}, "reset_unknown", nil},
		{"expired", []store.QuotaObservation{a, b, c}, "reset_expired", nil},
		{"decrease", []store.QuotaObservation{a, b, quotaObservation(3, c.At, 1, c.Windows[0].ResetsAt)}, "start_unknown", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := c.At
			if tc.name == "expired" {
				now = c.Windows[0].ResetsAt
			}
			r := usageQuotaRelations(tc.observations, q, now)
			compareEqual(t, r[0].Cycle["reason"], tc.reason)
			compareEqual(t, r[0].Cycle["start"], tc.start)
		})
	}
}

func checkQuotaRatio(t *testing.T) {
	q, at := quotaAnalysisQuery()
	reset := at.Add(3 * time.Hour)
	r := usageQuotaRelations([]store.QuotaObservation{
		quotaObservation(1, at, 10, reset), quotaObservation(2, at.Add(time.Hour), 20, reset), quotaObservation(3, at.Add(2*time.Hour), 50, reset),
	}, q, at.Add(2*time.Hour))
	for n, value := range []int64{100, 900} {
		usageQuotaVisit(r, store.UsageSample{At: at.Add(time.Duration(n+1) * time.Hour), Account: new("codex-auth")}, quotaTokenAggregate(value, true))
	}
	usageQuotaFinish(r, false)
	compareEqual(t, []any{r[0].Delta, r[0].Tokens, r[0].Ratio, r[0].Count, r[0].Candidates}, []any{40.0, int64(1000), new(.04), 2, 2})
	compareEqual(t, []any{r[0].Intervals[0].Ratio, r[0].Intervals[1].Ratio}, []any{new(.1), new(30.0 / 900)})
}

func checkQuotaScope(t *testing.T) {
	q, at := quotaAnalysisQuery()
	a := quotaObservation(1, at, 20, at.Add(3*time.Hour))
	a.Windows = append(a.Windows, store.QuotaWindow{Label: "1주 · Fable", UsedPercent: 40, ResetsAt: at.Add(7 * 24 * time.Hour)})
	b := quotaObservation(2, at.Add(time.Hour), 30, a.Windows[0].ResetsAt)
	b.Windows = append(b.Windows, store.QuotaWindow{Label: "1주 · Fable", UsedPercent: 42, ResetsAt: a.Windows[1].ResetsAt})
	other := quotaObservation(3, b.At, 99, b.Windows[0].ResetsAt)
	other.AccountKey = "codex-auth-2"
	r := usageQuotaRelations([]store.QuotaObservation{a, b, other}, q, b.At)
	for _, sample := range []store.UsageSample{
		{At: a.At, Account: new(a.AccountKey), Model: new("fable")},
		{At: b.At, Account: new(a.AccountKey), Model: new("model")},
		{At: b.At, Account: new(a.AccountKey), Model: new("FABLE-large")},
		{At: b.At, Account: new(other.AccountKey), Model: new("Fable")},
	} {
		usageQuotaVisit(r, sample, quotaTokenAggregate(100, true))
	}
	usageQuotaFinish(r, false)
	compareEqual(t, len(r), 3)
	compareEqual(t, []any{r[0].Label, r[0].Tokens, r[0].Delta, r[1].Label, r[1].Tokens, r[1].Delta, len(r[2].Intervals)}, []any{"1주 · Fable", int64(100), 2.0, "5h", int64(200), 10.0, 0})
	q.WindowAccount, q.WindowLabel = a.AccountKey, "1주 · Fable"
	r = usageQuotaRelations([]store.QuotaObservation{a, b, other}, q, b.At)
	usageQuotaVisit(r, store.UsageSample{At: b.At, Account: new(a.AccountKey)}, quotaTokenAggregate(100, true))
	usageQuotaFinish(r, false)
	compareEqual(t, []any{len(r), r[0].Intervals[0].Reason, r[0].Ratio}, []any{1, "token_scope_unknown", (*float64)(nil)})
}
