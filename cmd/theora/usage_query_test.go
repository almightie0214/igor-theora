package main

import (
	"context"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestUsageFilters(t *testing.T) {
	now := time.Date(2026, 3, 10, 16, 0, 0, 0, time.UTC)
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	t.Run("combined selections", func(t *testing.T) {
		values := url.Values{
			"mode": {"analysis"}, "from": {"2026-03-01T00:00:00.123456789+09:00"}, "to": {"2026-03-10T00:00:00+09:00"},
			"zone": {"Asia/Seoul"}, "bucket": {"hour"}, "by": {"account"},
			"project": {a, b}, "provider": {"codex", "claude"}, "account": {"disconnected", "null"},
			"model": {"retired/model"}, "goal": {a + "/G-1", b + "/G-1"}, "task": {a + "/G-1/T-1", b + "/G-1/T-1"},
			"stage": {"implement", "review"}, "attempt": {"01", "2"}, "round": {"3"}, "effort": {"high", "max"},
			"tier": {"actual-tier"}, "request_kind": {"response", "tried", "refresh"}, "status": {"completed", "failed", "incomplete"},
			"window_account": {"other-account"}, "window_label": {" 1주 · actual/model "},
		}
		got, err := parseUsageQuery(values.Encode(), now)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string][]*string{}
		for _, key := range []string{"project", "provider", "account", "model", "goal", "task", "stage", "attempt", "round", "effort", "tier", "request_kind", "status"} {
			for _, text := range values[key] {
				if text == "null" {
					want[key] = append(want[key], nil)
				} else if text == "01" {
					want[key] = append(want[key], new("1"))
				} else {
					want[key] = append(want[key], new(text))
				}
			}
		}
		if !reflect.DeepEqual(got.Filters, want) || got.By != "account" || got.Bucket != "hour" || got.Zone.String() != "Asia/Seoul" {
			t.Fatalf("conditions = %+v", got)
		}
		if got.From.Format(time.RFC3339Nano) != "2026-02-28T15:00:00.123456789Z" || got.To.Format(time.RFC3339) != "2026-03-09T15:00:00Z" {
			t.Fatalf("UTC bounds = %v / %v", got.From, got.To)
		}
		if got.WindowAccount != "other-account" || got.WindowLabel != " 1주 · actual/model " {
			t.Fatalf("window changed original key: %+v", got)
		}
	})
	t.Run("defaults and missing values", func(t *testing.T) {
		checkUsageDefaults(t, now)
	})
	t.Run("rejections", func(t *testing.T) {
		checkUsageQueryErrors(t, now, a)
	})
	t.Run("explicit zero instant bounds", checkUsageStoredRange)
}

func checkUsageDefaults(t *testing.T, now time.Time) {
	want := usageQuery{UsageRollupQuery: store.UsageRollupQuery{
		From: new(now.AddDate(0, 0, -7)), To: new(now), Zone: time.UTC, By: "provider", Bucket: "day", Filters: map[string][]*string{},
	}}
	for _, raw := range []string{"mode=analysis", "mode=analysis&project=all"} {
		got, err := parseUsageQuery(raw, now)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("default %q = %+v, %v", raw, got, err)
		}
	}
	got, err := parseUsageQuery("mode=analysis&zone=America%2FNew_York&bucket=week&by=task", now)
	if err != nil || got.To.Sub(*got.From) != 167*time.Hour || got.Bucket != "week" || got.By != "task" {
		t.Fatalf("DST default = %+v, %v", got, err)
	}
	values := url.Values{"mode": {"analysis"}}
	for _, key := range []string{"project", "provider", "account", "model", "goal", "task", "stage", "attempt", "round", "effort", "tier", "request_kind", "status"} {
		values[key] = []string{"null"}
	}
	got, err = parseUsageQuery(values.Encode(), now)
	if err != nil || len(got.Filters) != len(values)-1 {
		t.Fatalf("missing selections = %+v, %v", got, err)
	}
	for key := range values {
		if key != "mode" && !reflect.DeepEqual(got.Filters[key], []*string{nil}) {
			t.Errorf("%s missing selection became all: %v", key, got.Filters[key])
		}
	}
}

func checkUsageQueryErrors(t *testing.T, now time.Time, source string) {
	for name, suffix := range map[string]string{
		"unknown key": "&providers=codex", "path key": "&path=%2Fproject", "duplicate mode": "&mode=analysis",
		"bad encoding": "&model=%zz", "bad separator": "&model=a;provider=codex", "late malformed pair": "&provider=codex&model=%xx",
		"zone": "&zone=Mars%2FCity", "local zone": "&zone=Local", "zone path": "&zone=..%2FUTC", "numeric zone": "&zone=%2B09:00",
		"group": "&by=round", "bucket": "&bucket=month", "provider": "&provider=unknown", "late invalid enum": "&provider=codex&provider=unknown",
		"stage": "&stage=reviewer", "effort": "&effort=ultra", "request kind": "&request_kind=retry", "status": "&status=running",
		"zero attempt": "&attempt=0", "negative round": "&round=-1", "fraction": "&attempt=1.5", "overflow": "&round=99999999999999999999999999999",
		"signed integer": "&attempt=%2B1", "spaced integer": "&round=+1", "late invalid integer": "&round=1&round=0",
		"project path": "&project=%2Ftmp%2Fproject", "windows path": "&project=C%3A%5Cproject", "project name": "&project=display-name",
		"all mixed": "&project=all&project=" + source, "all repeated": "&project=all&project=all",
		"goal lacks source": "&goal=G-1", "goal extra component": "&goal=" + source + "/G-1/T-1", "goal empty ID": "&goal=" + source + "/", "goal slug": "&goal=" + source + "/same",
		"task lacks source": "&task=G-1/T-1", "task traversal": "&task=" + source + "/G-1/..", "task backslash": "&task=" + source + "/G-1/T-1%5Cx", "task slug": "&task=" + source + "/G-1/one",
		"invalid source key": "&goal=source/G-1", "task empty ID": "&task=" + source + "/G-1/", "task extra component": "&task=" + source + "/G-1/T-1/extra",
		"label alone": "&window_label=1주", "window account alone": "&window_account=codex", "control label": "&window_account=a&window_label=x%0Ay",
		"control text": "&model=x%00y", "invalid UTF8": "&account=%ff", "blank text": "&tier=+++",
		"from alone": "&from=2026-03-01T00:00:00Z", "to alone": "&to=2026-03-01T00:00:00Z",
	} {
		t.Run(name, func(t *testing.T) { rejectUsageQuery(t, "mode=analysis"+suffix, now) })
	}
	for _, key := range []string{"mode", "from", "to", "zone", "bucket", "by", "window_account", "window_label", "project", "provider", "account", "model", "goal", "task", "stage", "attempt", "round", "effort", "tier", "request_kind", "status"} {
		t.Run("empty "+key, func(t *testing.T) { rejectUsageQuery(t, "mode=analysis&"+key+"=", now) })
	}
	for key, value := range map[string]string{"zone": "UTC", "bucket": "day", "by": "model", "from": "2026-03-01T00:00:00Z", "to": "2026-03-10T00:00:00Z", "window_account": "a", "window_label": "1주"} {
		t.Run("duplicate "+key, func(t *testing.T) {
			values := url.Values{"mode": {"analysis"}, "from": {"2026-03-01T00:00:00Z"}, "to": {"2026-03-10T00:00:00Z"}, "window_account": {"a"}, "window_label": {"1주"}}
			values[key] = []string{value, value}
			rejectUsageQuery(t, values.Encode(), now)
		})
	}
	for name, bounds := range map[string][2]string{
		"bad date":       {"2026-02-30T00:00:00Z", "2026-03-10T00:00:00Z"},
		"missing offset": {"2026-03-01T00:00:00", "2026-03-10T00:00:00Z"},
		"bad end":        {"2026-03-01T00:00:00Z", "not-time"},
		"reverse":        {"2026-03-10T00:00:00Z", "2026-03-01T00:00:00Z"},
		"equal instants": {"2026-03-01T09:00:00+09:00", "2026-03-01T00:00:00Z"},
		"comma fraction": {"2026-03-01T00:00:00,5Z", "2026-03-10T00:00:00Z"},
		"one digit hour": {"2026-03-01T0:00:00Z", "2026-03-10T00:00:00Z"},
		"offset hour":    {"2026-03-01T00:00:00+24:00", "2026-03-10T00:00:00Z"},
		"offset minute":  {"2026-03-01T00:00:00+09:60", "2026-03-10T00:00:00Z"},
	} {
		t.Run(name, func(t *testing.T) {
			rejectUsageQuery(t, url.Values{"mode": {"analysis"}, "from": {bounds[0]}, "to": {bounds[1]}}.Encode(), now)
		})
	}
	rejectUsageQuery(t, "", now)
	rejectUsageQuery(t, "mode=scalar", now)
}

func checkUsageStoredRange(t *testing.T) {
	_, s := projectStore(t)
	seedTask(t, s)
	run := seedRun(t, s, "implement", 1)
	ctx := context.Background()
	now := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	for _, sample := range []struct {
		at      time.Time
		payload string
	}{
		{time.Time{}.Add(-time.Second), `{"Usage":{"Input":1,"Known":{"Input":true}}}`},
		{time.Time{}, `{"Usage":{"Input":2,"Known":{"Input":true}}}`},
		{now, `{"Usage":{"Input":4,"Known":{"Input":true}}}`},
	} {
		if err := s.AppendEvent(ctx, run, "model_response", sample.payload, sample.at); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		name, from, to string
		want           int64
	}{
		{"zero upper", "0000-12-31T23:59:59Z", "0001-01-01T00:00:00Z", 1},
		{"zero lower", "0001-01-01T00:00:00Z", "2026-03-10T00:00:01Z", 6},
		{"offset zero upper", "0001-01-01T08:59:59+09:00", "0001-01-01T09:00:00+09:00", 1},
		{"offset zero lower", "0001-01-01T09:00:00+09:00", "2026-03-10T09:00:01+09:00", 6},
	} {
		t.Run(row.name, func(t *testing.T) {
			q, err := parseUsageQuery(url.Values{"mode": {"analysis"}, "from": {row.from}, "to": {row.to}}.Encode(), now)
			if err != nil {
				t.Fatal(err)
			}
			q.Source = strings.Repeat("a", 64)
			got, err := s.UsageRollups(ctx, q.UsageRollupQuery)
			if err != nil || got.Total.Tokens["input"].Recorded != row.want {
				t.Fatalf("range %s / %s: input %+v, err %v; want %d", row.from, row.to, got.Total.Tokens["input"], err, row.want)
			}
		})
	}
	all, err := s.UsageRollups(ctx, store.UsageRollupQuery{})
	if err != nil || all.Total.Tokens["input"].Recorded != 7 {
		t.Fatalf("unbounded query changed: %+v, %v", all.Total, err)
	}
}

func rejectUsageQuery(t *testing.T, raw string, now time.Time) {
	_, err := parseUsageQuery(raw, now)
	if err == nil || consoleErrorCode(err) != 400 {
		t.Fatalf("query %q: expected input error (400), got %v", raw, err)
	}
}
