package claude

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func quotaFromHeaders(h http.Header) (codex.Quota, bool) {
	q := codex.Quota{}
	for i, key := range []string{"5h", "7d", "7d_oi"} {
		prefix := "anthropic-ratelimit-unified-" + key
		used, err := strconv.ParseFloat(h.Get(prefix+"-utilization"), 64)
		if err != nil || math.IsNaN(used) || used < 0 || used > 1 {
			continue
		}
		var reset time.Time
		if n, err := strconv.ParseInt(h.Get(prefix+"-reset"), 10, 64); err == nil {
			reset = time.Unix(n, 0).UTC()
		}
		severity := h.Get(prefix + "-status")
		switch severity {
		case "allowed":
			severity = "normal"
		case "allowed_warning":
			severity = "warning"
		}
		q.Windows = append(q.Windows, codex.QuotaWindow{Label: []string{"5h", "1주", "1주 · Fable"}[i], UsedPercent: used * 100, ResetsAt: reset, Severity: severity})
	}
	return q, len(q.Windows) > 0
}
