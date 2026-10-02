package studio

import (
	"net/http"
	"strconv"
	"time"
)

const codexResponseQuotaSource = "codex-response-rate-limits"

// Only complete windows are observations. No raw header or diagnostic survives
// this boundary. Durations are integral minutes (1..525600); reset is Unix
// seconds (1..253402300799, through year 9999). Past resets are not replenishment.
func decodeCodexQuotaHeaders(h http.Header, observed time.Time) *QuotaObservation {
	var windows []QuotaWindow
	for _, family := range []string{"primary", "secondary"} {
		if w, ok := decodeCodexQuotaWindow(h, family); ok {
			windows = append(windows, w)
		}
	}
	if len(windows) == 0 {
		return nil
	}
	return &QuotaObservation{Source: codexResponseQuotaSource, ObservedAt: observed, Windows: windows}
}

func decodeCodexQuotaWindow(h http.Header, family string) (QuotaWindow, bool) {
	prefix := "x-codex-" + family + "-"
	percent, err := strconv.ParseFloat(singleQuotaHeader(h, prefix+"used-percent"), 64)
	if err != nil || !validUsedPercent(&percent) {
		return QuotaWindow{}, false
	}
	minutes, err := strconv.ParseInt(singleQuotaHeader(h, prefix+"window-minutes"), 10, 64)
	if err != nil || minutes < 1 || minutes > 525600 {
		return QuotaWindow{}, false
	}
	reset, err := strconv.ParseInt(singleQuotaHeader(h, prefix+"reset-at"), 10, 64)
	if err != nil || reset < 1 || reset > 253402300799 {
		return QuotaWindow{}, false
	}
	return QuotaWindow{Name: family, UsedPercent: &percent, Duration: time.Duration(minutes) * time.Minute, ResetAt: time.Unix(reset, 0).UTC()}, true
}

func singleQuotaHeader(h http.Header, key string) string {
	values := h.Values(key)
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

func bindCodexResponseQuota(q *QuotaObservation, out DispatchEvidence, configuration uint64) {
	if q == nil {
		return
	}
	q.Revision = "dispatch-quota-" + out.Dispatch
	q.Scope = ObservationScope{"openai", "oauth", CodexProfile().Endpoint, out.OAuth.Grant.PrincipalRef}
	q.Binding = &ObservationBinding{Grant: out.OAuth.Grant, ConfigurationRevision: configuration}
}
