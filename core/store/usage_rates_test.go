package store

import (
	"fmt"
	"math"
	"testing"
)

func TestCacheRates(t *testing.T) {
	yes, no := true, false
	known := func(value int) UsageRateValue { return UsageRateValue{Value: value, Known: &yes} }
	t.Run("availability", func(t *testing.T) {
		for _, row := range []struct {
			name                    string
			input, cached, previous UsageRateValue
			hitReason, reuseReason  string
			hitRatio, reuseRatio    float64
		}{
			{"confirmed zero", known(100), known(0), known(50), "", "", 0, 0},
			{"positive historical values", UsageRateValue{Value: 100}, UsageRateValue{Value: 50}, UsageRateValue{Value: 50}, "unknown", "unknown", 0, 0},
			{"historical zero", known(100), UsageRateValue{}, known(50), "unknown", "unknown", 0, 0},
			{"absent cached", known(100), UsageRateValue{Known: &no}, known(50), "missing", "missing", 0, 0},
			{"absent input", UsageRateValue{Value: 100, Known: &no}, known(50), known(50), "missing", "", 0, 1},
			{"historical previous", known(100), known(50), UsageRateValue{Value: 50}, "", "unknown", .5, 0},
			{"absent previous", known(100), known(50), UsageRateValue{Known: &no}, "", "missing", .5, 0},
			{"zero denominators", known(0), known(0), known(0), "zero", "zero", 0, 0},
			{"negative input", known(-1), known(0), known(50), "invalid", "", 0, 0},
			{"negative cached", known(100), known(-1), known(50), "invalid", "invalid", 0, 0},
			{"negative previous", known(100), known(50), known(-1), "", "invalid", .5, 0},
			{"cached exceeds input", known(10), known(20), known(10), "invalid", "", 0, 1},
		} {
			t.Run(row.name, func(t *testing.T) {
				hit, reuse := CacheHit(row.input, row.cached), CacheReuse(row.cached, row.previous)
				if hit.Reason != row.hitReason || hit.Ratio != row.hitRatio || reuse.Reason != row.reuseReason || reuse.Ratio != row.reuseRatio {
					t.Fatalf("hit=%+v reuse=%+v, want %s/%g %s/%g", hit, reuse, row.hitReason, row.hitRatio, row.reuseReason, row.reuseRatio)
				}
			})
		}
	})
	t.Run("request mean and paired hit tokens", func(t *testing.T) {
		var totals CacheRateTotals
		for _, row := range [][3]int{{10000, 1000, 1000}, {20, 8, 10}, {100, 0, 1}} {
			totals.Add(known(row[0]), known(row[1]), known(row[2]))
		}
		if math.Abs(totals.ReuseSum/float64(totals.ReuseCount)-.6) > 1e-15 {
			t.Fatalf("100/80/0 request mean: %+v", totals)
		}
		totals.Add(known(1000000), UsageRateValue{}, known(100))
		totals.Add(known(1000000), UsageRateValue{Known: &no}, known(100))
		totals.Add(known(10), known(20), known(10))
		if totals.HitInput != 10120 || totals.HitCached != 1008 || totals.HitCount != 3 || totals.ReuseCount != 3 || totals.Total != 6 {
			t.Fatalf("invalid and unavailable requests changed valid sample coverage: %+v", totals)
		}
	})
	t.Run("cap before mean", func(t *testing.T) {
		var totals CacheRateTotals
		totals.Add(known(100), known(20), known(10))
		totals.Add(known(100), known(0), known(10))
		if totals.ReuseSum/float64(totals.ReuseCount) != .5 {
			t.Fatalf("capped request mean: %+v", totals)
		}
	})
	t.Run("round only after mean", func(t *testing.T) {
		var totals CacheRateTotals
		for _, cached := range []int{3344, 3344, 3349} {
			totals.Add(known(20000), known(cached), known(10000))
		}
		if got := fmt.Sprintf("%.1f%%", 100*totals.ReuseSum/float64(totals.ReuseCount)); got != "33.5%" {
			t.Fatalf("rounded mean = %s, totals=%+v", got, totals)
		}
	})
}
