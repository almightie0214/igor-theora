package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

type Quota struct {
	OrganizationID string        `json:"organization_id,omitempty"`
	Plan           string        `json:"plan"`
	Credits        string        `json:"credits"`
	Windows        []QuotaWindow `json:"windows"`
}

// MergeQuota keeps omitted fields, but a balance cannot follow a change of organization.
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
	orderWindows(into.Windows)
	if q.Plan != "" {
		into.Plan = q.Plan
	}
	if q.OrganizationID != "" && q.OrganizationID != into.OrganizationID {
		into.OrganizationID = q.OrganizationID
		into.Credits = ""
	}
	if q.Credits != "" {
		into.Credits = q.Credits
	}
	return into
}

// orderWindows puts the shorter windows of each limit first; the limits stay in the order the provider listed them.
func orderWindows(windows []QuotaWindow) {
	var limits []string
	for _, w := range windows {
		if _, limit := windowSpan(w.Label); !slices.Contains(limits, limit) {
			limits = append(limits, limit)
		}
	}
	slices.SortStableFunc(windows, func(a, b QuotaWindow) int {
		aHours, aLimit := windowSpan(a.Label)
		bHours, bLimit := windowSpan(b.Label)
		return cmp.Or(slices.Index(limits, aLimit)-slices.Index(limits, bLimit), cmp.Compare(aHours, bHours))
	})
}

// windowSpan splits a stored label such as "5h · Gemini Models" into the window's hours and what it limits.
// A label without a length is a limit of its own.
func windowSpan(label string) (hours float64, limit string) {
	span, limit, _ := strings.Cut(label, " · ")
	for _, unit := range []struct {
		name  string
		hours float64
	}{{"h", 1}, {"분", 1.0 / 60}, {"시간", 1}, {"일", 24}, {"주", 168}} {
		if count, ok := strings.CutSuffix(span, unit.name); ok {
			if n, err := strconv.ParseFloat(count, 64); err == nil {
				return n * unit.hours, limit
			}
		}
	}
	return 0, label
}

// WindowLabel translates the stored quota units only for display.
func WindowLabel(label string) string {
	parts := strings.Split(label, " · ")
	for i, part := range parts {
		switch part {
		case "기본":
			parts[i] = lang.Say("기본")
		case "추가":
			parts[i] = lang.Say("추가")
		case "1주":
			parts[i] = lang.Say("1주")
		case "구독":
			parts[i] = lang.Say("구독")
		case "모델":
			parts[i] = lang.Say("모델")
		case "요청":
			parts[i] = lang.Say("요청")
		case "토큰":
			parts[i] = lang.Say("토큰")
		default:
			parts[i] = windowDuration(part)
		}
	}
	return strings.Join(parts, " · ")
}

type QuotaWindow struct {
	Label       string    `json:"label"`
	UsedPercent float64   `json:"used_percent"`
	ResetsAt    time.Time `json:"resets_at"`
}

var ErrQuotaUnsupported = errors.New("provider quota unsupported")
var ErrQuotaFormat = errors.New("invalid provider quota JSON")

func (c *Client) Quota(ctx context.Context) (Quota, error) {
	if c.opts.QuotaURL == "" || c.opts.Quota == nil {
		return Quota{}, ErrQuotaUnsupported
	}
	data, err := c.query(ctx, c.opts.QuotaURL, "", 64<<10)
	if err != nil {
		return Quota{}, err
	}
	return c.opts.Quota(data)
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
		if *w.Used < 0 {
			continue
		}
		q.Windows = append(q.Windows, QuotaWindow{Label: quotaLabel(w.Seconds), UsedPercent: *w.Used, ResetsAt: time.Unix(w.Reset, 0).UTC()})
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
	return Quota{Credits: "$" + strconv.FormatFloat(*body.Balance, 'f', 2, 64)}, nil
}

func windowDuration(part string) string {
	for _, unit := range []string{"일", "시간", "분"} {
		if n, err := strconv.Atoi(strings.TrimSuffix(part, unit)); err == nil && strings.HasSuffix(part, unit) {
			switch unit {
			case "일":
				return lang.Say("%d일", n)
			case "시간":
				return lang.Say("%d시간", n)
			case "분":
				return lang.Say("%d분", n)
			}
		}
	}
	return part
}
