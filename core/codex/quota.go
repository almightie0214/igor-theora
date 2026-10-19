package codex

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

type Quota struct {
	Plan        string        `json:"plan"`
	Credits     string        `json:"credits"`
	CreditState string        `json:"credit_state"`
	Windows     []QuotaWindow `json:"windows"`
}

// creditState is "usable" or "none" when a source states it, else "".
func creditState(unlimited, has *bool) string {
	switch {
	case (unlimited != nil && *unlimited) || (has != nil && *has):
		return "usable"
	case has != nil:
		return "none"
	default:
		return ""
	}
}

// MergeQuota keeps other labels, lets later windows win by label, and
// replaces plan, credits, and credit state only when q states them.
func MergeQuota(into *Quota, q Quota) *Quota {
	if into == nil {
		into = &Quota{}
	}
	for _, next := range q.Windows {
		found := false
		for i := range into.Windows {
			if into.Windows[i].Label == next.Label {
				into.Windows[i], found = next, true
			}
		}
		if !found {
			into.Windows = append(into.Windows, next)
		}
	}
	for _, field := range []struct {
		to   *string
		from string
	}{{&into.Plan, q.Plan}, {&into.Credits, q.Credits}, {&into.CreditState, q.CreditState}} {
		if field.from != "" {
			*field.to = field.from
		}
	}
	return into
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
	case "coral":
		return coralQuota(data)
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
			Unlimited *bool  `json:"unlimited"`
			Has       *bool  `json:"has_credits"`
			Balance   string `json:"balance"`
		} `json:"credits"`
	}
	if json.Unmarshal(data, &body) != nil || body.Rate == nil {
		return Quota{}, ErrQuotaFormat
	}
	q := Quota{Plan: body.Plan, Windows: []QuotaWindow{}, CreditState: creditState(body.Credits.Unlimited, body.Credits.Has)}
	if body.Credits.Unlimited == nil || !*body.Credits.Unlimited {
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
		Extra struct {
			Enabled *bool `json:"is_enabled"`
		} `json:"extra_usage"`
	}
	if json.Unmarshal(data, &body) != nil || body.Limits == nil {
		return Quota{}, ErrQuotaFormat
	}
	q := Quota{Windows: []QuotaWindow{}}
	if body.Extra.Enabled != nil {
		q.CreditState = creditState(nil, body.Extra.Enabled)
	}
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

func coralQuota(data []byte) (Quota, error) {
	var body struct {
		Balance *float64 `json:"balance"`
	}
	if json.Unmarshal(data, &body) != nil || body.Balance == nil {
		return Quota{}, ErrQuotaFormat
	}
	q := Quota{Credits: "$" + strconv.FormatFloat(*body.Balance, 'f', 2, 64), CreditState: "none"}
	if *body.Balance > 0 {
		q.CreditState = "usable"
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
			Prepaid *billingValue `json:"prepaidBalance"`
			Cap     *billingValue `json:"onDemandCap"`
			Used    *billingValue `json:"onDemandUsed"`
		} `json:"config"`
	}
	if json.Unmarshal(data, &body) != nil || body.Config == nil {
		return Quota{}, ErrQuotaFormat
	}
	cfg := body.Config
	if cfg.Period.Type == "" || cfg.Period.End.IsZero() {
		return Quota{}, ErrQuotaFormat
	}
	// xAI omits creditUsagePercent while it is 0, e.g. right after the weekly reset.
	if cfg.Percent == nil {
		cfg.Percent = new(float64)
	}
	q := Quota{Windows: []QuotaWindow{}}
	if cfg.Prepaid != nil || cfg.Cap != nil || cfg.Used != nil {
		q.CreditState = "none"
		if cfg.Prepaid.amount() > 0 || cfg.Used.amount() < cfg.Cap.amount() {
			q.CreditState = "usable"
		}
	}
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

// billingValue is xAI's {"val": n}; n may also arrive as a decimal string.
type billingValue struct {
	Val json.RawMessage `json:"val"`
}

func (v *billingValue) amount() float64 {
	if v == nil {
		return 0
	}
	var n float64
	if json.Unmarshal(v.Val, &n) == nil {
		return n
	}
	var text string
	if json.Unmarshal(v.Val, &text) == nil {
		n, _ = strconv.ParseFloat(text, 64)
	}
	return n
}
