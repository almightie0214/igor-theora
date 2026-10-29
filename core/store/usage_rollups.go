package store

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"
)

// Goal/task values include Source: source/goal and source/goal/task.
// An absent filter selects all; an empty list selects none; nil selects unrecorded.
type UsageRollupQuery struct {
	Source     string
	From, To   *time.Time
	Through    *int64
	Filters    map[string][]*string
	By, Bucket string
	Zone       *time.Location
	Visit      func(UsageSample, UsageAggregate)
}

type UsageMeasure struct {
	Recorded, Confirmed                      int64
	ConfirmedN, MissingN, UnknownN, InvalidN int64
}

type UsageAggregate struct {
	Tokens                   map[string]UsageMeasure
	Cache                    CacheRateTotals
	HitReasons, ReuseReasons map[string]int64
}

type UsageRollupRow struct {
	Key *string
	UsageAggregate
}

type UsageTimeRollup struct {
	At time.Time
	UsageAggregate
}

type UsageFacet struct {
	Value *string
	Count int64
}

type UsageRollup struct {
	Upper  int64
	Total  UsageAggregate
	Rows   []UsageRollupRow
	Series []UsageTimeRollup
	Facets map[string][]UsageFacet
}

type usageKey struct {
	value   string
	missing bool
}

func usageValue(value *string) usageKey {
	if value == nil {
		return usageKey{missing: true}
	}
	return usageKey{value: *value}
}

func (k usageKey) pointer() *string {
	if k.missing {
		return nil
	}
	return new(k.value)
}

func usageOrdinal(value int) usageKey {
	if value == 0 {
		return usageKey{missing: true}
	}
	return usageKey{value: strconv.Itoa(value)}
}

func usageDimensions(s UsageSample, source string) map[string]usageKey {
	return map[string]usageKey{
		"project": {value: source}, "provider": usageValue(s.Provider),
		"account": usageValue(s.Account), "model": usageValue(s.Model),
		"goal": {value: source + "/" + s.Goal}, "task": {value: source + "/" + s.Goal + "/" + s.Task},
		"stage": {value: s.Stage}, "attempt": usageOrdinal(s.Attempt),
		"round": usageOrdinal(s.Round), "effort": usageValue(s.Effort),
		"tier": usageValue(s.ServiceTier), "request_kind": {value: s.RequestKind}, "status": usageValue(s.Status),
	}
}

// All projections are accumulated inside UsageSamples' one read transaction.
func (s *Store) UsageRollups(ctx context.Context, q UsageRollupQuery) (UsageRollup, error) {
	result := UsageRollup{Total: newUsageAggregate(), Rows: []UsageRollupRow{}, Series: []UsageTimeRollup{}, Facets: map[string][]UsageFacet{}}
	if err := q.normalize(); err != nil {
		return result, err
	}
	dimensions := usageDimensions(UsageSample{}, q.Source)
	groups, times := map[usageKey]UsageAggregate{}, map[time.Time]UsageAggregate{}
	facets := map[string]map[usageKey]int64{}
	for key := range dimensions {
		facets[key] = map[usageKey]int64{}
		for _, value := range q.Filters[key] {
			facets[key][usageValue(value)] = 0
		}
	}
	upper, err := s.UsageSamples(ctx, q.From, q.To, q.Through, func(sample UsageSample) error {
		values := usageDimensions(sample, q.Source)
		misses := usageFilterMisses(values, q.Filters)
		for key, value := range values {
			if len(misses) == 0 || len(misses) == 1 && misses[key] {
				facets[key][value]++
			}
		}
		if len(misses) != 0 {
			return nil
		}
		result.Total.add(sample)
		if q.Visit != nil {
			one := newUsageAggregate()
			one.add(sample)
			q.Visit(sample, one)
		}
		key := values[q.By]
		group, ok := groups[key]
		if !ok {
			group = newUsageAggregate()
		}
		group.add(sample)
		groups[key] = group
		at := usageBucket(sample.At, q.Bucket, q.Zone)
		bucket, ok := times[at]
		if !ok {
			bucket = newUsageAggregate()
		}
		bucket.add(sample)
		times[at] = bucket
		return nil
	})
	if err != nil {
		return result, err
	}
	result.Upper = upper
	for key, group := range groups {
		result.Rows = append(result.Rows, UsageRollupRow{key.pointer(), group})
	}
	sort.Slice(result.Rows, func(i, j int) bool {
		return usageKeyLess(usageValue(result.Rows[i].Key), usageValue(result.Rows[j].Key))
	})
	for at, group := range times {
		result.Series = append(result.Series, UsageTimeRollup{at, group})
	}
	sort.Slice(result.Series, func(i, j int) bool { return result.Series[i].At.Before(result.Series[j].At) })
	for key, counts := range facets {
		result.Facets[key] = []UsageFacet{}
		for value, count := range counts {
			result.Facets[key] = append(result.Facets[key], UsageFacet{value.pointer(), count})
		}
		sort.Slice(result.Facets[key], func(i, j int) bool {
			return usageKeyLess(usageValue(result.Facets[key][i].Value), usageValue(result.Facets[key][j].Value))
		})
	}
	return result, nil
}

func (q *UsageRollupQuery) normalize() error {
	dimensions := usageDimensions(UsageSample{}, q.Source)
	for key := range q.Filters {
		if _, ok := dimensions[key]; !ok {
			return fmt.Errorf("usage filter: unknown dimension %q", key)
		}
	}
	switch q.By {
	case "", "provider", "account", "model", "stage", "goal", "task":
	default:
		return fmt.Errorf("usage group: unknown dimension %q", q.By)
	}
	if q.Bucket == "" {
		q.Bucket = "day"
	}
	if q.Bucket != "hour" && q.Bucket != "day" && q.Bucket != "week" {
		return fmt.Errorf("usage bucket: unknown %q", q.Bucket)
	}
	if q.Zone == nil {
		q.Zone = time.UTC
	}
	return nil
}

func usageKeyLess(a, b usageKey) bool {
	if a.missing != b.missing {
		return a.missing
	}
	return a.value < b.value
}

func usageFilterMisses(values map[string]usageKey, filters map[string][]*string) map[string]bool {
	misses := map[string]bool{}
	for key, choices := range filters {
		misses[key] = true
		for _, choice := range choices {
			if values[key] == usageValue(choice) {
				delete(misses, key)
				break
			}
		}
	}
	return misses
}

func usageBucket(at time.Time, bucket string, zone *time.Location) time.Time {
	local := at.In(zone)
	if bucket == "hour" {
		start := at.Add(-time.Duration(local.Minute())*time.Minute - time.Duration(local.Second())*time.Second - time.Duration(local.Nanosecond()))
		// A clock shift can start a distinct hour segment between whole hours.
		bound, _ := local.ZoneBounds()
		if !bound.IsZero() && start.Before(bound) {
			start = bound
		}
		return start.UTC()
	}
	y, m, d := local.Date()
	// UTC here represents a calendar coordinate, not an instant in the zone.
	calendar := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	if bucket == "week" {
		calendar = calendar.AddDate(0, 0, -(int(calendar.Weekday())+6)%7)
	}
	return usageCalendarStart(local, calendar)
}

func usageCalendarStart(at, calendar time.Time) time.Time {
	for {
		_, offset := at.Zone()
		bound, _ := at.ZoneBounds()
		start := calendar.Add(-time.Duration(offset) * time.Second)
		if bound.IsZero() {
			return start.UTC()
		}
		if start.Before(bound) {
			start = bound
		}
		// Walk real offset intervals to include earlier repeated midnights and
		// stop at the first actual instant when a missing midnight is skipped.
		previous := bound.Add(-time.Nanosecond)
		_, previousOffset := previous.Zone()
		if previous.UTC().Add(time.Duration(previousOffset) * time.Second).Before(calendar) {
			return start.UTC()
		}
		at = previous
	}
}

func newUsageAggregate() UsageAggregate {
	tokens := map[string]UsageMeasure{}
	for _, key := range []string{"input", "cached", "output", "write_5m", "write_1h", "write", "uncached", "input_output"} {
		tokens[key] = UsageMeasure{}
	}
	return UsageAggregate{Tokens: tokens, HitReasons: map[string]int64{}, ReuseReasons: map[string]int64{}}
}

func sampleRate(value int64, known *UsageKnown, field, invalid bool) UsageRateValue {
	v := UsageRateValue{Value: int(value)}
	if known != nil {
		v.Known = new(field)
	}
	if invalid {
		v.Value = -1
	}
	return v
}

func measureReason(v UsageRateValue) string {
	return usageRateReason(v, v)
}

func (a *UsageAggregate) measure(key string, recorded int64, reason string) {
	m := a.Tokens[key]
	m.Recorded += recorded
	switch reason {
	case "":
		m.Confirmed += recorded
		m.ConfirmedN++
	case "unknown":
		m.UnknownN++
	case "missing":
		m.MissingN++
	default:
		m.InvalidN++
	}
	a.Tokens[key] = m
}

func (a *UsageAggregate) add(s UsageSample) {
	u := s.Usage
	k := UsageKnown{}
	if u.Known != nil {
		k = *u.Known
	}
	input := sampleRate(u.Input, u.Known, k.Input, u.invalid.Input)
	cached := sampleRate(u.CachedInput, u.Known, k.CachedInput, u.invalid.CachedInput)
	output := sampleRate(u.Output, u.Known, k.Output, u.invalid.Output)
	write5 := sampleRate(u.CacheWrite5m, u.Known, k.CacheWrite5m, u.invalid.CacheWrite5m)
	write1 := sampleRate(u.CacheWrite1h, u.Known, k.CacheWrite1h, u.invalid.CacheWrite1h)
	if measureReason(input) == "" && measureReason(cached) == "" && u.CachedInput > u.Input {
		cached.Value = -1
	}
	for _, metric := range []struct {
		key   string
		value int64
		rate  UsageRateValue
	}{
		{"input", u.Input, input}, {"cached", u.CachedInput, cached}, {"output", u.Output, output},
		{"write_5m", u.CacheWrite5m, write5}, {"write_1h", u.CacheWrite1h, write1},
	} {
		a.measure(metric.key, metric.value, measureReason(metric.rate))
	}
	a.measure("uncached", u.Input-u.CachedInput, usageRateReason(input, cached))
	a.measure("input_output", u.Input+u.Output, usageRateReason(input, output))
	a.addWrite(u, write5, write1)
	previous := UsageRateValue{Known: s.PrevInputKnown}
	if s.PrevInput != nil {
		previous.Value = int(*s.PrevInput)
	} else if previous.Known != nil && *previous.Known {
		previous.Value = -1
	}
	if s.RequestKind != "response" {
		previous = UsageRateValue{}
	}
	a.Cache.Add(input, cached, previous)
	hit, reuse := CacheHit(input, cached), CacheReuse(cached, previous)
	if hit.Reason == "invalid" {
		reuse.Reason = "invalid"
	} else if s.RequestKind != "response" {
		reuse.Reason = "request_kind"
	}
	a.HitReasons[hit.Reason]++
	a.ReuseReasons[reuse.Reason]++
}

func (a *UsageAggregate) addWrite(u SampleUsage, five, hour UsageRateValue) {
	value, reason := u.CacheWrite5m+u.CacheWrite1h, usageRateReason(five, hour)
	if u.CacheWriteTotal != nil {
		value, reason = *u.CacheWriteTotal, ""
		if value < 0 || measureReason(five) == "" && measureReason(hour) == "" && value != u.CacheWrite5m+u.CacheWrite1h {
			reason = "invalid"
		}
	}
	a.measure("write", value, reason)
}
