package codex

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func headerPercent(value string, max float64) (float64, bool) {
	n, err := strconv.ParseFloat(value, 64)
	return n, err == nil && !math.IsNaN(n) && n >= 0 && n <= max
}

func headerReset(value string) time.Time {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0).UTC()
}

func headerBool(value string) *bool {
	b := strings.EqualFold(value, "true")
	if b || strings.EqualFold(value, "false") {
		return &b
	}
	return nil
}

func codexQuotaHeaders(h http.Header, _ string) (Quota, bool) {
	q := Quota{Plan: h.Get("x-codex-plan-type")}
	q.CreditState = creditState(headerBool(h.Get("x-codex-credits-unlimited")), headerBool(h.Get("x-codex-credits-has-credits")))
	if !strings.EqualFold(h.Get("x-codex-credits-unlimited"), "True") {
		q.Credits = h.Get("x-codex-credits-balance")
	}
	for _, name := range []string{"primary", "secondary"} {
		prefix := "x-codex-" + name
		used, ok := headerPercent(h.Get(prefix+"-used-percent"), 100)
		minutes, err := strconv.ParseInt(h.Get(prefix+"-window-minutes"), 10, 64)
		if !ok || err != nil || minutes <= 0 || minutes > math.MaxInt64/60 {
			continue
		}
		q.Windows = append(q.Windows, QuotaWindow{Label: quotaLabel(minutes * 60), UsedPercent: used, ResetsAt: headerReset(h.Get(prefix + "-reset-at"))})
	}
	return q, len(q.Windows) > 0 || q.CreditState != ""
}

func xaiQuotaHeaders(h http.Header, _ string) (Quota, bool) {
	q := Quota{}
	for i, name := range []string{"requests", "tokens"} {
		limit, e := strconv.ParseInt(h.Get("x-ratelimit-limit-"+name), 10, 64)
		remaining, err := strconv.ParseInt(h.Get("x-ratelimit-remaining-"+name), 10, 64)
		if e != nil || err != nil || limit <= 0 || remaining < 0 || remaining > limit {
			continue
		}
		q.Windows = append(q.Windows, QuotaWindow{Label: []string{"요청", "토큰"}[i], UsedPercent: 100 * (1 - float64(remaining)/float64(limit))})
	}
	return q, len(q.Windows) > 0
}
