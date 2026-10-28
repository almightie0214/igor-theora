package store

// Known is nil when the producer did not record availability; false means absent.
type UsageRateValue struct {
	Value int
	Known *bool
}

type CacheRate struct {
	Ratio  float64
	Reason string
}

func usageRateReason(a, b UsageRateValue) string {
	switch {
	case a.Value < 0 || b.Value < 0:
		return "invalid"
	case a.Known == nil || b.Known == nil:
		return "unknown"
	case !*a.Known || !*b.Known:
		return "missing"
	default:
		return ""
	}
}

func CacheHit(input, cached UsageRateValue) CacheRate {
	if reason := usageRateReason(input, cached); reason != "" {
		return CacheRate{Reason: reason}
	}
	if cached.Value > input.Value {
		return CacheRate{Reason: "invalid"}
	}
	if input.Value == 0 {
		return CacheRate{Reason: "zero"}
	}
	return CacheRate{Ratio: float64(cached.Value) / float64(input.Value)}
}

func CacheReuse(cached, previous UsageRateValue) CacheRate {
	if reason := usageRateReason(cached, previous); reason != "" {
		return CacheRate{Reason: reason}
	}
	if previous.Value == 0 {
		return CacheRate{Reason: "zero"}
	}
	return CacheRate{Ratio: min(float64(cached.Value)/float64(previous.Value), 1)}
}

// Keep the hit token pair and reuse sum separately so groups can be combined
// without averaging their averages or borrowing an unconfirmed denominator.
type CacheRateTotals struct {
	HitInput, HitCached int64
	HitCount            int64
	ReuseSum            float64
	ReuseCount, Total   int64
}

func (s *CacheRateTotals) Add(input, cached, previous UsageRateValue) {
	s.Total++
	hit := CacheHit(input, cached)
	if hit.Reason == "" {
		s.HitInput += int64(input.Value)
		s.HitCached += int64(cached.Value)
		s.HitCount++
	}
	if hit.Reason == "invalid" {
		return
	}
	reuse := CacheReuse(cached, previous)
	if reuse.Reason == "" {
		s.ReuseSum += reuse.Ratio
		s.ReuseCount++
	}
}
