package codex

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const CodexPortalBase = "https://api.openai.com"

func (p *Portal) CodexBalance(ctx context.Context, client *http.Client, base string, now time.Time) (Quota, error) {
	data, err := p.request(ctx, client, base, "/v1/dashboard/billing/credit_grants", now, true)
	if err != nil {
		return Quota{}, err
	}
	var body struct {
		Object    json.RawMessage `json:"object"`
		Available json.RawMessage `json:"total_available"`
	}
	if json.Unmarshal(data, &body) != nil {
		return Quota{}, ErrQuotaFormat
	}
	if len(body.Object) != 0 {
		var object string
		if json.Unmarshal(body.Object, &object) != nil || object != "credit_summary" {
			return Quota{}, ErrQuotaFormat
		}
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(body.Available)))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return Quota{}, ErrQuotaFormat
	}
	number, ok := value.(json.Number)
	if !ok {
		return Quota{}, ErrQuotaFormat
	}
	balance, err := number.Float64()
	mantissa, _, _ := strings.Cut(strings.ToLower(number.String()), "e")
	positive := strings.ContainsAny(mantissa, "123456789")
	if err != nil || math.IsNaN(balance) || math.IsInf(balance, 0) || (positive && strings.HasPrefix(mantissa, "-")) {
		return Quota{}, ErrQuotaFormat
	}
	if balance == 0 {
		balance = 0 // Do not display a signed JSON zero as a negative balance.
	}
	q := Quota{Credits: "$" + strconv.FormatFloat(balance, 'f', 2, 64), CreditState: "none"}
	if positive {
		q.CreditState = "usable"
	}
	return q, nil
}

func validPortalHeader(value string) bool {
	if value == "" || strings.TrimSpace(value) != value {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < ' ' || value[i] == 0x7f {
			return false
		}
	}
	return true
}
