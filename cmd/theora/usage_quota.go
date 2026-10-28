package main

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

type usageQuotaInterval struct {
	From         time.Time             `json:"from"`
	To           time.Time             `json:"to"`
	FromUsed     float64               `json:"from_used"`
	ToUsed       float64               `json:"to_used"`
	FromReset    time.Time             `json:"from_reset"`
	ToReset      time.Time             `json:"to_reset"`
	FromSeq      int64                 `json:"from_seq"`
	ToSeq        int64                 `json:"to_seq"`
	Seconds      float64               `json:"seconds"`
	Delta        *float64              `json:"delta"`
	Reason       string                `json:"reason"`
	Tokens       map[string]consoleRow `json:"tokens"`
	Coverage     consoleRow            `json:"coverage"`
	Ratio        *float64              `json:"ratio"`
	usage        store.UsageAggregate
	scopeUnknown bool
}

type usageQuotaRelation struct {
	Account    string               `json:"account_key"`
	Label      string               `json:"label"`
	ModelScope string               `json:"model_scope"`
	Cycle      consoleRow           `json:"cycle"`
	Intervals  []usageQuotaInterval `json:"intervals"`
	Delta      float64              `json:"delta_sum"`
	Tokens     int64                `json:"tokens_sum"`
	Count      int                  `json:"interval_n"`
	Candidates int                  `json:"interval_m"`
	Ratio      *float64             `json:"ratio"`
}

type usageQuotaPoint struct {
	at     time.Time
	seq    int64
	window store.QuotaWindow
}

// All times, including the current-cycle check, are supplied by the caller.
func usageQuotaRelations(observations []store.QuotaObservation, q usageQuery, now time.Time) []usageQuotaRelation {
	ordered := append([]store.QuotaObservation(nil), observations...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].At.Equal(ordered[j].At) {
			return ordered[i].Seq < ordered[j].Seq
		}
		return ordered[i].At.Before(ordered[j].At)
	})
	keys := map[[2]string]bool{}
	for _, o := range ordered {
		if o.At.After(now) {
			continue
		}
		for _, w := range o.Windows {
			if q.WindowAccount == "" || q.WindowAccount == o.AccountKey && q.WindowLabel == w.Label {
				keys[[2]string{o.AccountKey, w.Label}] = true
			}
		}
	}
	result := []usageQuotaRelation{}
	for key := range keys {
		_, scope, _ := strings.Cut(key[1], " · ")
		r := usageQuotaRelation{Account: key[0], Label: key[1], ModelScope: scope, Intervals: []usageQuotaInterval{}}
		r.trace(ordered, q, now)
		result = append(result, r)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Account == result[j].Account {
			return result[i].Label < result[j].Label
		}
		return result[i].Account < result[j].Account
	})
	return result
}

func (r *usageQuotaRelation) trace(observations []store.QuotaObservation, q usageQuery, now time.Time) {
	var previous *usageQuotaPoint
	var start *time.Time
	boundary := ""
	r.Cycle = consoleRow{"start": (*time.Time)(nil), "end": nil, "reason": "unobserved"}
	for _, o := range observations {
		if o.AccountKey != r.Account || o.At.After(now) {
			continue
		}
		w, found := usageQuotaWindow(o.Windows, r.Label)
		if o.Kind == "error" || o.Kind == "replace" && !found {
			boundary = "observation_error"
			if o.Kind == "replace" {
				boundary = "disappeared"
			}
			start = nil
			r.Cycle = consoleRow{"start": (*time.Time)(nil), "end": nil, "reason": boundary}
			continue
		}
		if !found {
			continue
		}
		point := usageQuotaPoint{o.At, o.Seq, w}
		start = usageQuotaCycleStart(previous, point, start, boundary)
		if previous != nil {
			interval := usageQuotaPair(*previous, point, q, boundary)
			if !point.at.Before(*q.From) && previous.at.Before(*q.To) {
				r.Intervals = append(r.Intervals, interval)
			}
		}
		r.Cycle = usageQuotaCycle(start, w.ResetsAt, now)
		previous, boundary = &point, ""
	}
}

func usageQuotaCycle(start *time.Time, end, now time.Time) consoleRow {
	cycle := consoleRow{"start": start, "end": end, "reason": ""}
	switch {
	case end.IsZero():
		cycle["start"], cycle["end"], cycle["reason"] = (*time.Time)(nil), nil, "reset_unknown"
	case !end.After(now):
		cycle["start"], cycle["reason"] = (*time.Time)(nil), "reset_expired"
	case start == nil:
		cycle["reason"] = "start_unknown"
	}
	return cycle
}

func usageQuotaCycleStart(a *usageQuotaPoint, b usageQuotaPoint, start *time.Time, boundary string) *time.Time {
	if a == nil || boundary != "" || !b.window.ResetsAt.After(b.at) {
		return nil
	}
	if a.window.ResetsAt.Equal(b.window.ResetsAt) {
		if b.window.UsedPercent < a.window.UsedPercent {
			return nil
		}
		return start
	}
	// A previously observed reset can identify the start; label durations cannot.
	if a.window.ResetsAt.After(a.at) && a.window.ResetsAt.Equal(b.at) {
		return new(a.window.ResetsAt)
	}
	return nil
}

func usageQuotaWindow(windows []store.QuotaWindow, label string) (store.QuotaWindow, bool) {
	for _, w := range windows {
		if w.Label == label {
			return w, true
		}
	}
	return store.QuotaWindow{}, false
}

func usageQuotaPair(a, b usageQuotaPoint, q usageQuery, boundary string) usageQuotaInterval {
	i := usageQuotaInterval{From: a.at, To: b.at, FromSeq: a.seq, ToSeq: b.seq, FromUsed: a.window.UsedPercent, ToUsed: b.window.UsedPercent, FromReset: a.window.ResetsAt, ToReset: b.window.ResetsAt, Seconds: b.at.Sub(a.at).Seconds(), Reason: boundary}
	switch {
	case boundary != "":
	case !b.at.After(a.at):
		i.Reason = "same_at"
	case a.window.ResetsAt.IsZero() || b.window.ResetsAt.IsZero():
		i.Reason = "reset_unknown"
	case !a.window.ResetsAt.Equal(b.window.ResetsAt) || !b.window.ResetsAt.After(b.at):
		i.Reason = "reset_boundary"
	case !usageQuotaPercent(a.window.UsedPercent) || !usageQuotaPercent(b.window.UsedPercent):
		i.Reason = "invalid_percent"
	case b.window.UsedPercent < a.window.UsedPercent:
		i.Reason = "decrease"
	case a.at.Before(*q.From) || !b.at.Before(*q.To):
		i.Reason = "partial_period"
	default:
		i.Delta = new(b.window.UsedPercent - a.window.UsedPercent)
	}
	return i
}

func usageQuotaPercent(value float64) bool {
	return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func usageQuotaVisit(relations []usageQuotaRelation, sample store.UsageSample, aggregate store.UsageAggregate) {
	for ri := range relations {
		r := &relations[ri]
		for ii := range r.Intervals {
			i := &r.Intervals[ii]
			if !sample.At.After(i.From) || sample.At.After(i.To) {
				continue
			}
			if sample.Account == nil {
				i.scopeUnknown = true
				continue
			}
			if *sample.Account != r.Account {
				continue
			}
			if r.ModelScope != "" && sample.Model == nil {
				i.scopeUnknown = true
				continue
			}
			if sample.Model != nil && !windowApplies(r.Label, *sample.Model) {
				continue
			}
			mergeUsageAggregate(&i.usage, aggregate)
		}
	}
}

func usageQuotaMerge(dst, src []usageQuotaRelation) {
	for ri := range dst {
		for ii := range dst[ri].Intervals {
			a, b := &dst[ri].Intervals[ii], src[ri].Intervals[ii]
			mergeUsageAggregate(&a.usage, b.usage)
			a.scopeUnknown = a.scopeUnknown || b.scopeUnknown
		}
	}
}

func (i *usageQuotaInterval) finish(partial bool) bool {
	view := usageAggregateView(i.usage)
	i.Tokens, i.Coverage = view["tokens"].(map[string]consoleRow), view["coverage"].(consoleRow)
	if i.Reason != "" {
		return false
	}
	m := i.usage.Tokens["input_output"]
	switch {
	case partial:
		i.Reason = "partial_sources"
	case i.scopeUnknown:
		i.Reason = "token_scope_unknown"
	case m.ConfirmedN != i.usage.Cache.Total:
		i.Reason = "tokens_unconfirmed"
	default:
		if m.Confirmed > 0 {
			i.Ratio = new(*i.Delta / float64(m.Confirmed))
		} else {
			i.Reason = "zero_tokens"
		}
		return true
	}
	return false
}

func usageQuotaFinish(relations []usageQuotaRelation, partial bool) {
	for ri := range relations {
		r := &relations[ri]
		for ii := range r.Intervals {
			i := &r.Intervals[ii]
			if !i.finish(partial) {
				continue
			}
			r.Delta += *i.Delta
			r.Tokens += i.usage.Tokens["input_output"].Confirmed
			r.Count++
		}
		r.Candidates = len(r.Intervals)
		if r.Tokens > 0 {
			r.Ratio = new(r.Delta / float64(r.Tokens))
		}
	}
}
