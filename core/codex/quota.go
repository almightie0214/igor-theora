package codex

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

type Quota struct {
	Credits string        `json:"credits"`
	Windows []QuotaWindow `json:"windows"`
}

// MergeQuota keeps the previous balance when omitted.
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
	if q.Credits != "" {
		into.Credits = q.Credits
	}
	return into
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

func coralQuota(data []byte) (Quota, error) {
	var body struct {
		Balance *float64 `json:"balance"`
	}
	if json.Unmarshal(data, &body) != nil || body.Balance == nil {
		return Quota{}, ErrQuotaFormat
	}
	return Quota{Credits: "$" + strconv.FormatFloat(*body.Balance, 'f', 2, 64)}, nil
}
