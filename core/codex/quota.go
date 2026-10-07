package codex

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

type Quota struct {
	Plan    string        `json:"plan"`
	Credits string        `json:"credits"`
	Windows []QuotaWindow `json:"windows"`
}

type QuotaWindow struct {
	Label       string    `json:"label"`
	UsedPercent float64   `json:"used_percent"`
	ResetsAt    time.Time `json:"resets_at"`
	Severity    string    `json:"severity"`
}

var ErrQuotaUnsupported = errors.New("provider quota unsupported")
var ErrQuotaFormat = errors.New("invalid provider quota JSON")

func (c *Client) Quota(ctx context.Context) (Quota, error) {
	if c.opts.QuotaURL == "" {
		return Quota{}, ErrQuotaUnsupported
	}
	data, err := c.query(ctx, c.opts.QuotaURL, 64<<10)
	if err != nil {
		return Quota{}, err
	}
	switch c.auth.Provider {
	case "claude":
		return claudeQuota(data)
	case "xai":
		return xaiQuota(data)
	default:
		return codexQuota(data)
	}
}

func quotaLabel(seconds int64) string {
	if seconds == 604800 {
		return "1주"
	}
	return strconv.FormatFloat(float64(seconds)/3600, 'f', -1, 64) + "h"
}

func codexQuota(data []byte) (Quota, error) {
	type window struct {
		Used    *float64 `json:"used_percent"`
		Seconds int64    `json:"limit_window_seconds"`
		Reset   int64    `json:"reset_at"`
	}
	var body struct {
		Plan string `json:"plan_type"`
		Rate *struct {
			Primary   *window `json:"primary_window"`
			Secondary *window `json:"secondary_window"`
		} `json:"rate_limit"`
		Credits struct {
			Unlimited bool   `json:"unlimited"`
			Balance   string `json:"balance"`
		} `json:"credits"`
	}
	if json.Unmarshal(data, &body) != nil || body.Rate == nil {
		return Quota{}, ErrQuotaFormat
	}
	q := Quota{Plan: body.Plan, Windows: []QuotaWindow{}}
	if !body.Credits.Unlimited {
		q.Credits = body.Credits.Balance
	}
	for _, w := range []*window{body.Rate.Primary, body.Rate.Secondary} {
		if w == nil {
			continue
		}
		if w.Used == nil {
			return Quota{}, ErrQuotaFormat
		}
		if *w.Used < 0 || *w.Used > 100 {
			continue
		}
		q.Windows = append(q.Windows, QuotaWindow{Label: quotaLabel(w.Seconds), UsedPercent: *w.Used, ResetsAt: time.Unix(w.Reset, 0).UTC()})
	}
	return q, nil
}

func claudeQuota(data []byte) (Quota, error) {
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
	}
	if json.Unmarshal(data, &body) != nil || body.Limits == nil {
		return Quota{}, ErrQuotaFormat
	}
	q := Quota{Windows: []QuotaWindow{}}
	for _, w := range body.Limits {
		if w.Percent == nil || w.Kind == "" {
			return Quota{}, ErrQuotaFormat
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
		q.Windows = append(q.Windows, QuotaWindow{Label: label, UsedPercent: *w.Percent, ResetsAt: w.ResetsAt, Severity: w.Severity})
	}
	return q, nil
}

func xaiQuota(data []byte) (Quota, error) {
	var body struct {
		Config *struct {
			Percent *float64 `json:"creditUsagePercent"`
			Period  struct {
				Type string    `json:"type"`
				End  time.Time `json:"end"`
			} `json:"currentPeriod"`
		} `json:"config"`
	}
	if json.Unmarshal(data, &body) != nil || body.Config == nil {
		return Quota{}, ErrQuotaFormat
	}
	cfg := body.Config
	if cfg.Percent == nil || cfg.Period.Type == "" || cfg.Period.End.IsZero() {
		return Quota{}, ErrQuotaFormat
	}
	q := Quota{Windows: []QuotaWindow{}}
	if *cfg.Percent < 0 || *cfg.Percent > 100 {
		return q, nil
	}
	label := cfg.Period.Type
	if label == "USAGE_PERIOD_TYPE_WEEKLY" {
		label = "1주"
	}
	q.Windows = append(q.Windows, QuotaWindow{Label: label, UsedPercent: *cfg.Percent, ResetsAt: cfg.Period.End})
	return q, nil
}
