package studio

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

func quotaHeaders(h http.Header, family, percent string, reset time.Time) {
	h.Set("x-codex-"+family+"-used-percent", percent)
	h.Set("x-codex-"+family+"-window-minutes", "300")
	h.Set("x-codex-"+family+"-reset-at", strconv.FormatInt(reset.Unix(), 10))
}

func TestQuotaHeaderNumbers(t *testing.T) {
	now := time.Now().UTC()
	for _, field := range []string{"used-percent", "window-minutes", "reset-at"} {
		cases := []string{"", "NaN", "Inf", "-Inf", "bad", "-1", "1,2", "1e999"}
		switch field {
		case "used-percent":
			cases = append(cases, "100.01")
		case "window-minutes":
			cases = append(cases, "0", "0.5", "525601", "9223372036854775807")
		case "reset-at":
			cases = append(cases, "0", "1.5", "253402300800", "9223372036854775807")
		}
		for _, value := range cases {
			t.Run(field+"/"+value, func(t *testing.T) {
				h := http.Header{}
				quotaHeaders(h, "primary", "25.5", now.Add(time.Hour))
				h.Set("x-codex-primary-"+field, value)
				if q := decodeCodexQuotaHeaders(h, now); q != nil {
					t.Fatal("invalid window accepted", q)
				}
			})
		}
	}
	if decodeCodexQuotaHeaders(http.Header{}, now) != nil {
		t.Fatal("absent headers synthesized quota")
	}
}

func TestQuotaHeaderComplete(t *testing.T) {
	now := time.Now().UTC()
	for _, percent := range []string{"0", "25.5", "100"} {
		h := http.Header{}
		quotaHeaders(h, "primary", percent, now.Add(time.Hour))
		quotaHeaders(h, "secondary", "75", now.Add(7*24*time.Hour))
		h.Set("x-codex-unlisted-used-percent", "90")
		q := decodeCodexQuotaHeaders(h, now)
		want, _ := strconv.ParseFloat(percent, 64)
		if q == nil || len(q.Windows) != 2 || *q.Windows[0].UsedPercent != want || q.Windows[0].Duration != 5*time.Hour || q.Windows[0].ResetAt.Unix() != now.Add(time.Hour).Unix() {
			t.Fatal("valid headers lost", q)
		}
		h.Add("x-codex-primary-used-percent", "3")
		q = decodeCodexQuotaHeaders(h, now)
		if len(q.Windows) != 1 || q.Windows[0].Name != "secondary" {
			t.Fatal("duplicate field accepted")
		}
		h.Del("x-codex-secondary-reset-at")
		if decodeCodexQuotaHeaders(h, now) != nil {
			t.Fatal("partial window accepted")
		}
	}
}

func TestQuotaWindowMerge(t *testing.T) {
	now := time.Now().UTC()
	percent := func(p float64) *float64 { return &p }
	old := QuotaObservation{ObservedAt: now.Add(-time.Hour), Windows: []QuotaWindow{{Name: "primary", UsedPercent: percent(20)}, {Name: "secondary", UsedPercent: percent(30)}}}
	primary := QuotaObservation{ObservedAt: now, Windows: []QuotaWindow{{Name: "primary", UsedPercent: percent(0)}}}
	secondary := QuotaObservation{ObservedAt: now.Add(time.Minute), Windows: []QuotaWindow{{Name: "secondary", UsedPercent: percent(80)}}}
	for _, observations := range [][]QuotaObservation{{old, primary, secondary}, {secondary, primary, old}} {
		got := mergeOperatorQuotaWindows(observations)
		if *got.Windows[0].UsedPercent != 0 || *got.Windows[1].UsedPercent != 80 || !got.ObservedAt.Equal(secondary.ObservedAt) {
			t.Fatal(got)
		}
	}
}
