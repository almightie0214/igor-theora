package main

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type usageQuery struct {
	store.UsageRollupQuery
	WindowAccount, WindowLabel string
}

func parseUsageQuery(raw string, now time.Time) (usageQuery, error) {
	q := usageQuery{UsageRollupQuery: store.UsageRollupQuery{
		Filters: map[string][]*string{}, By: "provider", Bucket: "day", Zone: time.UTC,
	}}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return q, consoleInvalid("invalid usage query encoding")
	}
	if err := q.parseUsageFilters(values); err != nil {
		return q, err
	}
	if values.Get("mode") != "analysis" {
		return q, consoleInvalid("usage mode must be analysis")
	}
	if err := q.parseUsageRange(values, now); err != nil {
		return q, err
	}
	for key, target := range map[string]*string{"by": &q.By, "bucket": &q.Bucket} {
		if text, ok := values[key]; ok {
			*target = text[0]
		}
	}
	if !slices.Contains([]string{"provider", "account", "model", "stage", "goal", "task"}, q.By) || !slices.Contains([]string{"hour", "day", "week"}, q.Bucket) {
		return q, consoleInvalid("invalid usage group or bucket")
	}
	q.WindowAccount, q.WindowLabel = values.Get("window_account"), values.Get("window_label")
	if (q.WindowAccount == "") != (q.WindowLabel == "") {
		return q, consoleInvalid("usage window requires account and original label")
	}
	if q.WindowAccount != "" && (!usageQueryText(q.WindowAccount) || !usageQueryText(q.WindowLabel)) {
		return q, consoleInvalid("invalid usage window account or label")
	}
	return q, nil
}

func (q *usageQuery) parseUsageFilters(values url.Values) error {
	for key, entries := range values {
		choices, known := usageFilterChoices(key)
		if known {
			for _, text := range entries {
				value, err := usageFilterValue(key, text, choices)
				if err != nil {
					return err
				}
				q.Filters[key] = append(q.Filters[key], value)
			}
			continue
		}
		if !slices.Contains([]string{"mode", "from", "to", "zone", "bucket", "by", "window_account", "window_label"}, key) || len(entries) != 1 || entries[0] == "" {
			return consoleInvalid("unknown, empty or repeated usage argument: " + key)
		}
	}
	if projects := values["project"]; slices.Contains(projects, "all") {
		if len(projects) != 1 {
			return consoleInvalid("usage project=all must be selected alone")
		}
		delete(q.Filters, "project")
	}
	return nil
}

func (q *usageQuery) parseUsageRange(values url.Values, now time.Time) error {
	if text, ok := values["zone"]; ok {
		zone, err := time.LoadLocation(text[0])
		if err != nil || text[0] == "Local" {
			return consoleInvalid("invalid usage IANA zone")
		}
		q.Zone = zone
	}
	from, hasFrom := values["from"]
	to, hasTo := values["to"]
	if hasFrom != hasTo {
		return consoleInvalid("usage from and to must be specified together")
	}
	if !hasFrom {
		q.To = new(now.UTC())
		q.From = new(now.In(q.Zone).AddDate(0, 0, -7).UTC())
		return nil
	}
	for _, bound := range []struct {
		text string
		at   **time.Time
	}{{from[0], &q.From}, {to[0], &q.To}} {
		at, err := time.Parse(time.RFC3339Nano, bound.text)
		if err != nil || !usageRFC3339(bound.text) {
			return consoleInvalid("invalid usage RFC3339 bound")
		}
		*bound.at = new(at.UTC())
	}
	if !q.From.Before(*q.To) {
		return consoleInvalid("usage from must be before to")
	}
	return nil
}

// time.Parse also accepts comma fractions, one-digit hours and offset 24:60.
func usageRFC3339(text string) bool {
	if len(text) < 20 || text[13] != ':' || text[16] != ':' || strings.Contains(text, ",") {
		return false
	}
	if text[len(text)-1] == 'Z' {
		return true
	}
	offset := text[len(text)-6:]
	return offset[1:3] < "24" && offset[4:6] < "60"
}

func usageFilterChoices(key string) ([]string, bool) {
	switch key {
	case "provider":
		return config.Providers, true
	case "stage":
		return []string{"prepare", "implement", "capture", "gate", "review", "merge", "curate", "goal_review", "design", "retro", "design_review", "check", "wiki", "grade", "advisor"}, true
	case "request_kind":
		return []string{"response", "refresh", "tried"}, true
	case "status":
		return []string{"completed", "incomplete", "failed"}, true
	case "effort":
		return []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}, true
	case "project", "account", "model", "goal", "task", "attempt", "round", "tier":
		return nil, true
	}
	return nil, false
}

func usageFilterValue(key, text string, choices []string) (*string, error) {
	if text == "null" {
		return nil, nil
	}
	if !usageQueryText(text) || len(choices) > 0 && !slices.Contains(choices, text) {
		return nil, consoleInvalid("invalid usage " + key)
	}
	switch key {
	case "project":
		if text != "all" && !usageSourceID(text) {
			return nil, consoleInvalid("usage project must be a registered source ID")
		}
	case "goal", "task":
		if !usageWorkKey(key, text) {
			return nil, consoleInvalid("invalid source-qualified usage " + key)
		}
	case "attempt", "round":
		n, err := strconv.Atoi(text)
		if err != nil || n <= 0 || strings.Trim(text, "0123456789") != "" {
			return nil, consoleInvalid("usage " + key + " must be a positive integer")
		}
		text = strconv.Itoa(n)
	}
	return new(text), nil
}

func usageSourceID(text string) bool {
	return len(text) == 64 && strings.Trim(text, "0123456789abcdef") == ""
}

func usageWorkKey(key, text string) bool {
	parts := strings.Split(text, "/")
	count := 2
	if key == "task" {
		count = 3
	}
	if len(parts) != count || !usageSourceID(parts[0]) {
		return false
	}
	reserved := store.ReservedGoal(parts[1])
	if !reserved && !graph.ValidGoalID(parts[1]) {
		return false
	}
	if key == "task" {
		if reserved {
			return parts[2] == parts[1]
		}
		return graph.ValidTaskID(parts[2])
	}
	return true
}

func usageQueryText(text string) bool {
	return strings.TrimSpace(text) != "" && utf8.ValidString(text) && !strings.ContainsFunc(text, unicode.IsControl)
}
