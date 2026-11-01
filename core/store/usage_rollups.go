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
	Source   string
	From, To *time.Time
	Filters  map[string][]*string
	By       string
	Bucket   string
	Zone     *time.Location
	Visit    func(UsageSample, UsageAggregate)
}

type UsageMeasure struct {
	Recorded, Confirmed            int64
	ConfirmedN, MissingN, InvalidN int64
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
	if err := s.UsageSamples(ctx, q.From, q.To, func(sample UsageSample) error {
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
	}); err != nil {
		return result, err
	}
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

// Buckets start at the zone's local clock hour, date or Monday; a zone that skips
// or repeats one of those boundaries is not searched for a nearby instant.
func usageBucket(at time.Time, bucket string, zone *time.Location) time.Time {
	local := at.In(zone)
	y, m, d := local.Date()
	if bucket == "hour" {
		return time.Date(y, m, d, local.Hour(), 0, 0, 0, zone)
	}
	if bucket == "week" {
		return time.Date(y, m, d, 0, 0, 0, 0, zone).AddDate(0, 0, -(int(local.Weekday())+6)%7)
	}
	return time.Date(y, m, d, 0, 0, 0, 0, zone)
}

func newUsageAggregate() UsageAggregate {
	tokens := map[string]UsageMeasure{}
	for _, key := range []string{"input", "cached", "output", "write_5m", "write_1h", "write", "uncached", "input_output"} {
		tokens[key] = UsageMeasure{}
	}
	return UsageAggregate{Tokens: tokens, HitReasons: map[string]int64{}, ReuseReasons: map[string]int64{}}
}

func sampleRate(value *int64) UsageRateValue {
	if value == nil {
		return UsageRateValue{Known: new(bool)}
	}
	return UsageRateValue{Value: int(*value), Known: new(true)}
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
	case "missing":
		m.MissingN++
	default:
		m.InvalidN++
	}
	a.Tokens[key] = m
}

// Unrecorded counts stay NULL, and a request that is not a response has no prompt to reuse.
func (a *UsageAggregate) add(s UsageSample) {
	u := s.Usage
	input, cached, output := sampleRate(u.Input), sampleRate(u.CachedInput), sampleRate(u.Output)
	write5, write1 := sampleRate(u.CacheWrite5m), sampleRate(u.CacheWrite1h)
	if measureReason(input) == "" && measureReason(cached) == "" && cached.Value > input.Value {
		cached.Value = -1
	}
	for _, metric := range []struct {
		key      string
		recorded int64
		rate     UsageRateValue
	}{
		{"input", sampleTokens(u.Input), input}, {"cached", sampleTokens(u.CachedInput), cached},
		{"output", sampleTokens(u.Output), output},
		{"write_5m", sampleTokens(u.CacheWrite5m), write5}, {"write_1h", sampleTokens(u.CacheWrite1h), write1},
	} {
		a.measure(metric.key, metric.recorded, measureReason(metric.rate))
	}
	a.measure("uncached", sampleTokens(u.Input)-sampleTokens(u.CachedInput), usageRateReason(input, cached))
	a.measure("input_output", sampleTokens(u.Input)+sampleTokens(u.Output), usageRateReason(input, output))
	a.addWrite(u, write5, write1)
	previous := sampleRate(s.PrevInput)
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

func sampleTokens(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func (a *UsageAggregate) addWrite(u SampleUsage, five, hour UsageRateValue) {
	a.measure("write", sampleTokens(u.CacheWrite5m)+sampleTokens(u.CacheWrite1h), usageRateReason(five, hour))
}
