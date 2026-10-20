package claude

import (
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

// quotaFromHeaders reads every unified <k>-utilization header. An unknown k
// is a window of the requested model only, labelled "<k> · <model>".
func quotaFromHeaders(h http.Header, model string) (codex.Quota, bool) {
	q := codex.Quota{}
	for _, key := range unifiedKeys(h) {
		prefix := unifiedPrefix + key
		used, err := strconv.ParseFloat(h.Get(prefix+"-utilization"), 64)
		if err != nil || math.IsNaN(used) || used < 0 || used > 1 {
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
		q.Windows = append(q.Windows, codex.QuotaWindow{Label: label, UsedPercent: used * 100, ResetsAt: reset, Severity: severity(h.Get(prefix + "-status"))})
	}
	switch h.Get(unifiedPrefix + "overage-status") {
	case "allowed", "allowed_warning":
		q.CreditState = "usable"
	case "rejected":
		q.CreditState = "none"
	}
	return q, len(q.Windows) > 0 || q.CreditState != ""
}

// windowLabel keeps 7d_oi as "1주 · Fable", the oauth/usage label of the same
// window. Without a model an unknown key has no scope and is dropped.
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

// unifiedKeys lists 5h, 7d, 7d_oi first, then unknown keys in name order.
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

func severity(status string) string {
	switch status {
	case "allowed":
		return "normal"
	case "allowed_warning":
		return "warning"
	default:
		return status
	}
}

func claudeQuota(data []byte) (codex.Quota, error) {
	var body struct {
		Limits []struct {
			Kind     string    `json:"kind"`
			Percent  *float64  `json:"percent"`
			Severity string    `json:"severity"`
			ResetsAt time.Time `json:"resets_at"`
			Scope    struct {
				Model struct {
					Name string `json:"display_name"`
				} `json:"model"`
			} `json:"scope"`
		} `json:"limits"`
		Extra struct {
			Enabled *bool `json:"is_enabled"`
		} `json:"extra_usage"`
	}
	if json.Unmarshal(data, &body) != nil || body.Limits == nil {
		return codex.Quota{}, codex.ErrQuotaFormat
	}
	q := codex.Quota{Windows: []codex.QuotaWindow{}}
	if body.Extra.Enabled != nil {
		q.CreditState = "none"
		if *body.Extra.Enabled {
			q.CreditState = "usable"
		}
	}
	for _, w := range body.Limits {
		if w.Percent == nil || w.Kind == "" {
			return codex.Quota{}, codex.ErrQuotaFormat
		}
		if *w.Percent < 0 || *w.Percent > 100 {
			continue
		}
		label := w.Kind
		switch w.Kind {
		case "session":
			label = "5h"
		case "weekly_all":
			label = "1주"
		case "weekly_scoped":
			name := w.Scope.Model.Name
			if name == "" {
				name = "모델"
			}
			label = "1주 · " + name
		}
		q.Windows = append(q.Windows, codex.QuotaWindow{Label: label, UsedPercent: *w.Percent, ResetsAt: w.ResetsAt, Severity: w.Severity})
	}
	return q, nil
}
