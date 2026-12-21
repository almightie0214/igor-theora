package claude

import (
	"cmp"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

const unifiedPrefix = "anthropic-ratelimit-unified-"

func quotaFromHeaders(h http.Header, model string) (codex.Quota, bool) {
	q := codex.Quota{}
	for _, key := range unifiedKeys(h) {
		prefix := unifiedPrefix + key
		used, err := strconv.ParseFloat(h.Get(prefix+"-utilization"), 64)
		used *= 100
		if err != nil || math.IsNaN(used) || math.IsInf(used, 0) || used < 0 {
			continue
		}
		label := windowLabel(key, model)
		if label == "" {
			continue
		}
		var reset time.Time
		if n, err := strconv.ParseInt(h.Get(prefix+"-reset"), 10, 64); err == nil {
			reset = time.Unix(n, 0).UTC()
		}
		q.Windows = append(q.Windows, codex.QuotaWindow{Label: label, UsedPercent: used, ResetsAt: reset})
	}
	return q, len(q.Windows) > 0
}

func windowLabel(key, model string) string {
	switch key {
	case "5h":
		return "5h"
	case "7d":
		return "1주"
	case "7d_oi":
		return "1주 · Fable"
	}
	if model == "" {
		return ""
	}
	return key + " · " + model
}

// Use the same labels as response headers so updates replace the corresponding windows.
func subscriptionQuota(data []byte) (codex.Quota, error) {
	var body struct {
		Limits []struct {
			Kind     string    `json:"kind"`
			Percent  *float64  `json:"percent"`
			ResetsAt time.Time `json:"resets_at"`
			Scope    struct {
				Model struct {
					Name string `json:"display_name"`
				} `json:"model"`
			} `json:"scope"`
		} `json:"limits"`
	}
	if json.Unmarshal(data, &body) != nil || body.Limits == nil {
		return codex.Quota{}, codex.ErrQuotaFormat
	}
	var q codex.Quota
	for _, w := range body.Limits {
		if w.Percent == nil || w.Kind == "" {
			return codex.Quota{}, codex.ErrQuotaFormat
		}
		if *w.Percent < 0 {
			continue
		}
		label := w.Kind
		switch w.Kind {
		case "session":
			label = windowLabel("5h", "")
		case "weekly_all":
			label = windowLabel("7d", "")
		case "weekly_scoped":
			label = windowLabel("7d", "") + " · " + cmp.Or(w.Scope.Model.Name, "모델")
		}
		q.Windows = append(q.Windows, codex.QuotaWindow{Label: label, UsedPercent: *w.Percent, ResetsAt: w.ResetsAt})
	}
	return q, nil
}

func unifiedKeys(h http.Header) []string {
	known := []string{"5h", "7d", "7d_oi"}
	var keys, unknown []string
	for name := range h {
		rest := strings.TrimPrefix(strings.ToLower(name), unifiedPrefix)
		key, ok := strings.CutSuffix(rest, "-utilization")
		if !ok || key == "" || len(rest) == len(name) {
			continue
		}
		if !slices.Contains(known, key) {
			unknown = append(unknown, key)
		}
	}
	for _, key := range known {
		if h.Get(unifiedPrefix+key+"-utilization") != "" {
			keys = append(keys, key)
		}
	}
	slices.Sort(unknown)
	return append(keys, unknown...)
}
