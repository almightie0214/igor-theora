package codex

import (
	"net/http"
	"strconv"
)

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
