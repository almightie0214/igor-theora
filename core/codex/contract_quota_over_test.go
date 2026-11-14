package codex

import (
	"errors"
	"fmt"
	"testing"
)

func checkQuotaPercentages(t *testing.T) {
	t.Run("headers", checkCodexHeaderPercentages)
	for _, provider := range []struct {
		name, body string
		parse      func([]byte) (Quota, error)
	}{
		{"codex", `{"rate_limit":{"primary_window":{"used_percent":%s,"limit_window_seconds":604800,"reset_at":1791374400}}}`, codexQuota},
		{"xai", `{"config":{"creditUsagePercent":%s,"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","end":"2026-10-08T12:00:00Z"}}}`, xaiQuota},
	} {
		t.Run(provider.name, func(t *testing.T) {
			for _, tc := range []struct {
				used    string
				want    float64
				invalid bool
			}{
				{"0", 0, false}, {"101", 101, false}, {"1e307", 1e307, false},
				{"-1", -1, false}, {"NaN", 0, true}, {"Infinity", 0, true}, {"1e309", 0, true}, {`"bad"`, 0, true},
			} {
				t.Run(tc.used, func(t *testing.T) {
					q, err := provider.parse([]byte(fmt.Sprintf(provider.body, tc.used)))
					if tc.invalid {
						if !errors.Is(err, ErrQuotaFormat) {
							t.Fatalf("quota=%+v err=%v", q, err)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					if tc.want < 0 {
						if len(q.Windows) != 0 {
							t.Fatalf("negative percentage kept: %+v", q)
						}
						return
					}
					if len(q.Windows) != 1 || q.Windows[0].UsedPercent != tc.want || q.Windows[0].Label != "1주" || q.Windows[0].ResetsAt.IsZero() {
						t.Fatalf("quota=%+v", q)
					}
				})
			}
		})
	}
}

func checkCodexHeaderPercentages(t *testing.T) {
	for _, tc := range []struct {
		used string
		want float64
		ok   bool
	}{
		{"0", 0, true}, {"101", 101, true}, {"1e307", 1e307, true},
		{"-1", 0, false}, {"NaN", 0, false}, {"Inf", 0, false}, {"-Inf", 0, false}, {"1e309", 0, false}, {"bad", 0, false},
	} {
		t.Run(tc.used, func(t *testing.T) {
			q, ok := codexQuotaHeaders(quotaHeader("primary", tc.used, "300"), "m")
			if ok != tc.ok || (len(q.Windows) == 1) != tc.ok {
				t.Fatalf("quota=%+v valid=%v", q, ok)
			}
			if tc.ok && (q.Windows[0].UsedPercent != tc.want || q.Windows[0].ResetsAt.Unix() != 1791374400) {
				t.Fatalf("quota=%+v", q)
			}
		})
	}
}
