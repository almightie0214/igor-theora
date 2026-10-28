package store

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestUsageRollups(t *testing.T) {
	t.Run("request mean paired hit and merging", checkRollupRates)
	t.Run("mixed coverage", checkRollupCoverage)
	t.Run("invalid and missing values", checkRollupInvalid)
	t.Run("filters and self excluding facets", checkRollupFilters)
	t.Run("period and DST", checkRollupTime)
	t.Run("shifted clock boundaries", checkRollupClockBoundaries)
	t.Run("errors", checkRollupErrors)
}

func readRollup(t *testing.T, s *Store, q UsageRollupQuery) UsageRollup {
	got, err := s.UsageRollups(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func appendRollup(t *testing.T, s *Store, run int64, at time.Time, provider string, input, cached, previous int64) int64 {
	data, err := json.Marshal(map[string]any{
		"Provider": provider, "Usage": SampleUsage{Input: input, CachedInput: cached, Known: &UsageKnown{Input: true, CachedInput: true}},
		"Cache": map[string]any{"PrevInput": previous, "PrevInputKnown": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return appendSample(t, s, run, "model_response", string(data), at)
}

func checkRollupRates(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	run := sampleRun(t, s, 0, "implement", at)
	appendRollup(t, s, run, at, "a", 10000, 1000, 1000)
	appendRollup(t, s, run, at.AddDate(0, 0, 1), "b", 20, 8, 10)
	upper := appendRollup(t, s, run, at.AddDate(0, 0, 1), "b", 100, 0, 1)
	appendRollup(t, s, run, at.AddDate(0, 0, 2), "a", 100, 20, 10)
	appendRollup(t, s, run, at.AddDate(0, 0, 2), "a", 100, 0, 10)
	var visited []int64
	q := UsageRollupQuery{Source: "p", By: "provider", Through: &upper, Visit: func(sample UsageSample, one UsageAggregate) {
		visited = append(visited, sample.Usage.Input)
		if one.Cache.Total != 1 || one.Tokens["input"].Confirmed != sample.Usage.Input {
			t.Errorf("sample aggregate: %+v sample %+v", one, sample)
		}
	}}
	got := readRollup(t, s, q)
	if !reflect.DeepEqual(visited, []int64{10000, 20, 100}) {
		t.Fatalf("callback event upper: %v", visited)
	}
	want := CacheRateTotals{HitInput: 10120, HitCached: 1008, HitCount: 3, ReuseSum: 1.8, ReuseCount: 3, Total: 3}
	assertRollupCache(t, got.Total.Cache, want)
	if got.Upper != upper || math.Abs(got.Total.Cache.ReuseSum/3-.6) > 1e-15 || float64(got.Total.Cache.HitCached)/float64(got.Total.Cache.HitInput) == .6 {
		t.Fatalf("request mean and token hit: %+v", got)
	}
	assertRollupMerge(t, got)
	if !reflect.DeepEqual(got.Facets["provider"], []UsageFacet{{new("a"), 1}, {new("b"), 2}}) {
		t.Fatalf("facets passed event upper: %+v", got.Facets)
	}
	q.Through = nil
	got = readRollup(t, s, q)
	want.HitInput, want.HitCached, want.HitCount = 10320, 1028, 5
	want.ReuseSum, want.ReuseCount, want.Total = 2.8, 5, 5
	assertRollupCache(t, got.Total.Cache, want)
	assertRollupMerge(t, got)
	if len(got.Rows) != 2 || *got.Rows[0].Key != "a" || got.Rows[0].Cache.Total != 3 || len(got.Series) != 3 {
		t.Fatalf("groups/buckets: %+v", got)
	}
	q.Filters = map[string][]*string{"provider": {new("b")}}
	visited = nil
	selected := readRollup(t, s, q)
	if !reflect.DeepEqual(visited, []int64{20, 100}) {
		t.Fatalf("callback filters: %v", visited)
	}
	if math.Abs(selected.Total.Cache.ReuseSum/float64(selected.Total.Cache.ReuseCount)-.4) > 1e-15 {
		t.Fatalf("filtered previous input was replaced: %+v", selected.Total.Cache)
	}
}

func assertRollupCache(t *testing.T, got, want CacheRateTotals) {
	if math.Abs(got.ReuseSum-want.ReuseSum) > 1e-15 {
		t.Errorf("reuse sum %g want %g", got.ReuseSum, want.ReuseSum)
	}
	got.ReuseSum = want.ReuseSum
	if got != want {
		t.Errorf("cache %+v want %+v", got, want)
	}
}

func assertRollupMerge(t *testing.T, got UsageRollup) {
	for _, groups := range [][]UsageAggregate{rollupGroups(got.Rows), rollupTimes(got.Series)} {
		var cache CacheRateTotals
		tokens := map[string]UsageMeasure{}
		for _, group := range groups {
			cache.HitInput += group.Cache.HitInput
			cache.HitCached += group.Cache.HitCached
			cache.HitCount += group.Cache.HitCount
			cache.ReuseSum += group.Cache.ReuseSum
			cache.ReuseCount += group.Cache.ReuseCount
			cache.Total += group.Cache.Total
			for key, m := range group.Tokens {
				a := tokens[key]
				tokens[key] = UsageMeasure{a.Recorded + m.Recorded, a.Confirmed + m.Confirmed, a.ConfirmedN + m.ConfirmedN, a.MissingN + m.MissingN, a.UnknownN + m.UnknownN, a.InvalidN + m.InvalidN}
			}
		}
		assertRollupCache(t, cache, got.Total.Cache)
		if !reflect.DeepEqual(tokens, got.Total.Tokens) {
			t.Fatalf("merged tokens %+v total %+v", tokens, got.Total.Tokens)
		}
	}
}

func rollupGroups(rows []UsageRollupRow) []UsageAggregate {
	var groups []UsageAggregate
	for _, row := range rows {
		groups = append(groups, row.UsageAggregate)
	}
	return groups
}

func rollupTimes(rows []UsageTimeRollup) []UsageAggregate {
	var groups []UsageAggregate
	for _, row := range rows {
		groups = append(groups, row.UsageAggregate)
	}
	return groups
}

func checkRollupCoverage(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	run := sampleRun(t, s, 0, "implement", at)
	for _, payload := range []string{
		`{"Usage":{"Input":100,"CachedInput":40,"Output":10,"CacheWrite5m":2,"CacheWrite1h":3,"CacheWriteTotal":5,"Known":{"Input":true,"CachedInput":true,"Output":true,"CacheWrite5m":true,"CacheWrite1h":true}},"Cache":{"PrevInput":80,"PrevInputKnown":true}}`,
		`{"Usage":{"Input":100,"CachedInput":0,"Output":0,"CacheWrite5m":0,"CacheWrite1h":0,"CacheWriteTotal":0,"Known":{"Input":true,"CachedInput":true,"Output":true,"CacheWrite5m":true,"CacheWrite1h":true}},"Cache":{"PrevInput":50,"PrevInputKnown":true}}`,
		`{"Usage":{"Input":1000000,"CachedInput":100,"Output":10},"Cache":{"PrevInput":100}}`,
		`{"Usage":{"Input":2000000,"Output":20,"Known":{"Input":true,"Output":true}},"Cache":{"PrevInput":80,"PrevInputKnown":true}}`,
		`{"Refresh":true,"Usage":{"Input":100,"CachedInput":50,"Output":10,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Cache":{"PrevInput":80,"PrevInputKnown":true},"Tried":[{"Usage":{"Input":20,"CachedInput":10,"Output":2,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Cache":{"PrevInput":10,"PrevInputKnown":true}}]}`,
	} {
		appendSample(t, s, run, "model_response", payload, at)
	}
	var visited []UsageMeasure
	got := readRollup(t, s, UsageRollupQuery{Source: "p", By: "model", Visit: func(_ UsageSample, one UsageAggregate) {
		visited = append(visited, one.Tokens["input_output"])
	}})
	wantVisited := []UsageMeasure{
		{Recorded: 110, Confirmed: 110, ConfirmedN: 1},
		{Recorded: 100, Confirmed: 100, ConfirmedN: 1},
		{Recorded: 1000010, UnknownN: 1},
		{Recorded: 2000020, Confirmed: 2000020, ConfirmedN: 1},
		{Recorded: 110, Confirmed: 110, ConfirmedN: 1},
		{Recorded: 22, Confirmed: 22, ConfirmedN: 1},
	}
	if !reflect.DeepEqual(visited, wantVisited) {
		t.Errorf("callback paired coverage: %+v want %+v", visited, wantVisited)
	}
	assertRollupCache(t, got.Total.Cache, CacheRateTotals{HitInput: 320, HitCached: 100, HitCount: 4, ReuseSum: .5, ReuseCount: 2, Total: 6})
	for key, want := range map[string]UsageMeasure{
		"input":        {Recorded: 3000320, Confirmed: 2000320, ConfirmedN: 5, UnknownN: 1},
		"cached":       {Recorded: 200, Confirmed: 100, ConfirmedN: 4, MissingN: 1, UnknownN: 1},
		"output":       {Recorded: 52, Confirmed: 42, ConfirmedN: 5, UnknownN: 1},
		"write":        {Recorded: 5, Confirmed: 5, ConfirmedN: 2, MissingN: 3, UnknownN: 1},
		"uncached":     {Recorded: 3000120, Confirmed: 220, ConfirmedN: 4, MissingN: 1, UnknownN: 1},
		"input_output": {Recorded: 3000372, Confirmed: 2000362, ConfirmedN: 5, UnknownN: 1},
	} {
		if got.Total.Tokens[key] != want {
			t.Errorf("%s %+v want %+v", key, got.Total.Tokens[key], want)
		}
	}
	if got.Total.HitReasons["missing"] != 1 || got.Total.HitReasons["unknown"] != 1 || got.Total.ReuseReasons["unknown"] != 1 || got.Total.ReuseReasons["request_kind"] != 2 {
		t.Errorf("reasons: %+v", got.Total)
	}
	assertRollupMerge(t, got)
}

func checkRollupInvalid(t *testing.T) {
	for _, row := range []struct {
		name, usage, cache, metric, reason string
		hit, reuse, confirmed              int64
	}{
		{"missing numeric with true flag", `{"Input":100,"Known":{"Input":true,"CachedInput":true}}`, `{"PrevInput":50,"PrevInputKnown":true}`, "cached", "invalid", 0, 0, 0},
		{"null numeric with true flag", `{"Input":100,"CachedInput":null,"Known":{"Input":true,"CachedInput":true}}`, `{"PrevInput":50,"PrevInputKnown":true}`, "cached", "invalid", 0, 0, 0},
		{"negative", `{"Input":100,"CachedInput":-1,"Known":{"Input":true,"CachedInput":true}}`, `{"PrevInput":50,"PrevInputKnown":true}`, "cached", "invalid", 0, 0, 0},
		{"exceeds input", `{"Input":10,"CachedInput":20,"Known":{"Input":true,"CachedInput":true}}`, `{"PrevInput":10,"PrevInputKnown":true}`, "cached", "invalid", 0, 0, 0},
		{"null previous with true flag", `{"Input":100,"CachedInput":0,"Known":{"Input":true,"CachedInput":true}}`, `{"PrevInput":null,"PrevInputKnown":true}`, "cached", "", 1, 0, 0},
		{"zero input", `{"Input":0,"CachedInput":0,"Known":{"Input":true,"CachedInput":true}}`, `{"PrevInput":50,"PrevInputKnown":true}`, "input", "", 0, 1, 0},
		{"input absent reuse known", `{"CachedInput":20,"Known":{"CachedInput":true}}`, `{"PrevInput":10,"PrevInputKnown":true}`, "input", "missing", 0, 1, 0},
		{"write disagreement", `{"CacheWriteTotal":9,"CacheWrite5m":2,"CacheWrite1h":3,"Known":{"CacheWrite5m":true,"CacheWrite1h":true}}`, `{}`, "write", "invalid", 0, 0, 0},
		{"write aggregate only", `{"CacheWriteTotal":7,"Known":{}}`, `{}`, "write", "", 0, 0, 7},
		{"write partial split", `{"CacheWrite5m":2,"Known":{"CacheWrite5m":true}}`, `{}`, "write", "missing", 0, 0, 0},
		{"write exact splits", `{"CacheWrite5m":2,"CacheWrite1h":3,"Known":{"CacheWrite5m":true,"CacheWrite1h":true}}`, `{}`, "write", "", 0, 0, 5},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			addTasks(t, s)
			at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
			run := sampleRun(t, s, 0, "implement", at)
			appendSample(t, s, run, "model_response", `{"Usage":`+row.usage+`,"Cache":`+row.cache+`}`, at)
			var visited []UsageAggregate
			got := readRollup(t, s, UsageRollupQuery{Visit: func(_ UsageSample, one UsageAggregate) {
				visited = append(visited, one)
			}})
			if len(visited) != 1 || !reflect.DeepEqual(visited[0], got.Total) {
				t.Fatalf("callback invalid/missing/zero: %+v total %+v", visited, got.Total)
			}
			m := got.Total.Tokens[row.metric]
			counts := map[string]int64{"": m.ConfirmedN, "missing": m.MissingN, "unknown": m.UnknownN, "invalid": m.InvalidN}
			if counts[row.reason] != 1 || m.Confirmed != row.confirmed || got.Total.Cache.HitCount != row.hit || got.Total.Cache.ReuseCount != row.reuse {
				t.Fatalf("%s: %+v", row.name, got.Total)
			}
		})
	}
}

func checkRollupFilters(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	run := sampleRun(t, s, 0, "implement", at)
	for _, payload := range []string{
		`{"Provider":"a","Account":"a1","Model":"x","Status":"completed","Effort":"high","ServiceTier":"fast"}`,
		`{"Provider":"b","Account":"b1","Model":"x"}`,
		`{"Provider":"b","Account":"b1","Model":"y"}`,
		`{"Provider":"c","Account":"c1","Model":"x"}`,
		`{"Model":"x"}`,
	} {
		appendSample(t, s, run, "model_response", payload, at)
	}
	q := UsageRollupQuery{Source: "p", By: "account", Filters: map[string][]*string{"provider": {new("a"), new("b")}, "model": {new("x")}}}
	got := readRollup(t, s, q)
	if got.Total.Cache.Total != 2 || len(got.Rows) != 2 {
		t.Fatalf("OR/AND %+v", got)
	}
	wantProviders := []UsageFacet{{nil, 1}, {new("a"), 1}, {new("b"), 1}, {new("c"), 1}}
	wantModels := []UsageFacet{{new("x"), 2}, {new("y"), 1}}
	if !reflect.DeepEqual(got.Facets["provider"], wantProviders) || !reflect.DeepEqual(got.Facets["model"], wantModels) {
		t.Fatalf("self excluded facets %+v", got.Facets)
	}
	q.Filters["provider"] = []*string{new("gone")}
	got = readRollup(t, s, q)
	if got.Total.Cache.Total != 0 || len(got.Rows) != 0 || len(got.Series) != 0 || got.Total.Tokens["input"] != (UsageMeasure{}) {
		t.Fatalf("empty selection: %+v", got)
	}
	if len(got.Facets["provider"]) != 5 || got.Facets["provider"][4].Count != 0 || *got.Facets["provider"][4].Value != "gone" {
		t.Fatalf("lost selected option: %+v", got.Facets)
	}
	for _, row := range []struct {
		filters map[string][]*string
		want    int64
	}{
		{map[string][]*string{"provider": {nil}}, 1},
		{map[string][]*string{"provider": {}}, 0},
		{map[string][]*string{"project": {new("p")}, "goal": {new("p/g")}, "task": {new("p/g/a")}, "stage": {new("implement")}, "attempt": {new("3")}, "round": {new("2")}, "request_kind": {new("response")}, "status": {new("completed")}, "tier": {new("fast")}, "effort": {new("high")}}, 1},
		{map[string][]*string{"task": {new("other/g/a")}}, 0},
	} {
		q.Filters = row.filters
		if count := readRollup(t, s, q).Total.Cache.Total; count != row.want {
			t.Errorf("filters %+v got %d want %d", row.filters, count, row.want)
		}
	}
}

func checkRollupTime(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name, from, to string
		hours          int
		starts         []string
	}{
		{"spring", "2026-03-08T00:00:00-05:00", "2026-03-09T00:00:00-04:00", 23, []string{"2026-03-08T01:30:00-05:00", "2026-03-08T03:30:00-04:00"}},
		{"fall", "2026-11-01T00:00:00-04:00", "2026-11-02T00:00:00-05:00", 25, []string{"2026-11-01T01:30:00-04:00", "2026-11-01T01:30:00-05:00"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			addTasks(t, s)
			from, _ := time.Parse(time.RFC3339, row.from)
			to, _ := time.Parse(time.RFC3339, row.to)
			run := sampleRun(t, s, 0, "implement", from)
			appendRollup(t, s, run, from.Add(-time.Second), "a", 1, 0, 1)
			appendRollup(t, s, run, from, "a", 1, 0, 1)
			for _, text := range row.starts {
				at, _ := time.Parse(time.RFC3339, text)
				appendRollup(t, s, run, at, "a", 1, 0, 1)
			}
			appendRollup(t, s, run, to, "a", 1, 0, 1)
			q := UsageRollupQuery{Source: "p", From: &from, To: &to, Bucket: "hour", Zone: zone}
			got := readRollup(t, s, q)
			if got.Total.Cache.Total != 3 || len(got.Series) != 3 {
				t.Fatalf("half open/DST hours %+v", got)
			}
			for i, text := range row.starts {
				at, _ := time.Parse(time.RFC3339, text)
				if !got.Series[i+1].At.Equal(at.Add(-30 * time.Minute)) {
					t.Errorf("hour %s", got.Series[i+1].At)
				}
			}
			q.Bucket = "day"
			got = readRollup(t, s, q)
			if len(got.Series) != 1 || !got.Series[0].At.Equal(from) || int(to.Sub(from).Hours()) != row.hours {
				t.Fatalf("local day %+v", got.Series)
			}
			q.Bucket = "week"
			got = readRollup(t, s, q)
			want := from.In(zone).AddDate(0, 0, -6)
			if len(got.Series) != 1 || !got.Series[0].At.Equal(want) {
				t.Fatalf("Monday bucket %+v want %s", got.Series, want)
			}
		})
	}
}

func checkRollupClockBoundaries(t *testing.T) {
	for _, row := range []struct {
		zone, bucket, at, utc, local string
	}{
		{"Australia/Lord_Howe", "hour", "2026-10-04T02:45:00+11:00", "2026-10-03T15:30:00Z", "2026-10-04T02:30:00+11:00"},
		{"Australia/Lord_Howe", "hour", "2026-04-05T01:45:00+10:30", "2026-04-04T15:00:00Z", "2026-04-05T01:30:00+10:30"},
		{"America/Sao_Paulo", "day", "2018-11-04T12:00:00-02:00", "2018-11-04T03:00:00Z", "2018-11-04T01:00:00-02:00"},
		{"America/Sao_Paulo", "week", "2018-11-04T12:00:00-02:00", "2018-10-29T03:00:00Z", "2018-10-29T00:00:00-03:00"},
		{"America/Havana", "day", "2026-11-01T12:00:00-05:00", "2026-11-01T04:00:00Z", "2026-11-01T00:00:00-04:00"},
	} {
		t.Run(row.zone+"/"+row.bucket+"/"+row.at, func(t *testing.T) {
			zone, err := time.LoadLocation(row.zone)
			if err != nil {
				t.Fatal(err)
			}
			at, err := time.Parse(time.RFC3339, row.at)
			if err != nil {
				t.Fatal(err)
			}
			s := newStore(t)
			addTasks(t, s)
			run := sampleRun(t, s, 0, "implement", at)
			appendRollup(t, s, run, at, "a", 100, 40, 80)
			got := readRollup(t, s, UsageRollupQuery{Source: "p", Bucket: row.bucket, Zone: zone})
			if len(got.Series) != 1 {
				t.Fatalf("series %+v", got.Series)
			}
			start := got.Series[0].At
			if start.Format(time.RFC3339) != row.utc || start.In(zone).Format(time.RFC3339) != row.local {
				t.Errorf("start %s (%s), want %s (%s)", start.Format(time.RFC3339), start.In(zone).Format(time.RFC3339), row.utc, row.local)
			}
			if got.Series[0].Tokens["input"].Confirmed != 100 || got.Series[0].Cache.ReuseCount != 1 {
				t.Fatalf("bucket metrics %+v", got.Series[0])
			}
		})
	}
}

func checkRollupErrors(t *testing.T) {
	s := newStore(t)
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	negative := int64(-1)
	for _, q := range []UsageRollupQuery{{Filters: map[string][]*string{"bogus": {}}}, {By: "bogus"}, {Bucket: "bogus"}, {From: &at, To: &at}, {Through: &negative}} {
		if _, err := s.UsageRollups(context.Background(), q); err == nil {
			t.Errorf("accepted %+v", q)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.UsageRollups(ctx, UsageRollupQuery{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UsageRollups(context.Background(), UsageRollupQuery{}); err == nil {
		t.Fatal("SQL failure became zero")
	}
}
