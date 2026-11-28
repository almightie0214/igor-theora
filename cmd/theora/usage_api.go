package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleUsageAPIRoutes() []consoleRoute {
	return []consoleRoute{{path: "/api/usage", method: http.MethodGet, api: func(r *http.Request, _ *store.Store, project string) (any, error, int) {
		return consoleRouteResult(consoleUsageAPI(r, project, time.Now()))
	}}}
}

func consoleUsageAPI(r *http.Request, project string, now time.Time) (consoleRow, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, consoleInvalid("invalid usage query encoding")
	}
	if _, ok := query["mode"]; !ok {
		return nil, consoleInvalid("mode required")
	}
	return consoleUsageAnalysis(r, project, now)
}

func consoleUsageAnalysis(r *http.Request, project string, now time.Time) (consoleRow, error) {
	q, err := parseUsageQuery(r.URL.RawQuery, now)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	projects := consoleProjectSources(project)
	result := consoleRow{
		"filters": q.Filters, "from": q.From, "to": q.To, "zone": q.Zone.String(),
		"by": q.By, "bucket": q.Bucket, "window_account": q.WindowAccount, "window_label": q.WindowLabel,
		"as_of": now.UTC(), "partial": false, "registry_error": "", "errors": []consoleRow{},
	}
	if projects.Error != "" {
		result["registry_error"] = "project registry could not be read"
		usageReadError(result, "registry", "project registry could not be read")
	}
	quotas, history, homeErr := usageHomeQuota(ctx, nil, nil)
	usageQuotaHomeView(result, quotas, history, homeErr, q)
	relations := usageQuotaRelations(history.Observations, q, now)
	quotaPartial := projects.Error != ""
	combined := store.UsageRollup{}
	tasks := map[string]store.TaskTitle{}
	goals := map[string]store.GoalTitle{}
	sources := []consoleRow{}
	selected, read := 0, 0
	for _, source := range projects.Sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		included := usageProjectSelected(q.Filters, source.ID)
		if included {
			selected++
		}
		row := consoleRow{"id": source.ID, "name": source.Name, "prefix": source.Prefix, "current": source.Current, "as_of": time.Now().UTC(), "error": ""}
		query := q.UsageRollupQuery
		query.Source = source.ID
		local := usageQuotaRelations(history.Observations, q, now)
		query.Visit = func(sample store.UsageSample, aggregate store.UsageAggregate) {
			usageQuotaVisit(local, sample, aggregate)
		}
		rollup, titles, goalTitles, failure := usageSourceRollup(ctx, projects, query)
		if failure != nil {
			row["error"] = "project usage could not be read"
			usageReadError(result, source.ID, "project usage could not be read")
			quotaPartial = quotaPartial || included
		} else {
			mergeUsageRollup(&combined, rollup)
			mergeUsageTitles(tasks, titles, source.ID)
			mergeUsageTitles(goals, goalTitles, source.ID)
			usageQuotaMerge(relations, local)
			if included {
				read++
			}
		}
		sources = append(sources, row)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	available := read > 0 || selected == 0 && projects.Error == ""
	result["sources"], result["available"], result["tasks"], result["goals"] = sources, available, tasks, goals
	usageRollupView(result, combined)
	if !available {
		result["total"], result["coverage"] = nil, nil
	}
	usageQuotaFinish(relations, quotaPartial)
	result["relations"] = relations
	return result, ctx.Err()
}

func mergeUsageTitles[T any](dst, src map[string]T, source string) {
	for key, title := range src {
		dst[source+"/"+key] = title
	}
}

func usageQuotaHomeView(result consoleRow, quotas []store.Quota, history store.QuotaHistory, err error, q usageQuery) {
	result["home_available"] = err == nil
	observations := []store.QuotaObservation{}
	for _, o := range history.Observations {
		if !o.At.Before(*q.From) && o.At.Before(*q.To) {
			observations = append(observations, o)
		}
	}
	result["quotas"], result["observations"] = quotas, observations
	result["collected_since"] = history.CollectedSince
	if err != nil {
		usageReadError(result, "home", "account quota data could not be read")
	}
}

func usageProjectSelected(filters map[string][]*string, id string) bool {
	for _, key := range []string{"project", "goal", "task"} {
		values, exists := filters[key]
		if !exists {
			continue
		}
		matches := false
		for _, value := range values {
			if value == nil {
				continue
			}
			source := *value
			if key != "project" {
				source, _, _ = strings.Cut(source, "/")
			}
			matches = matches || source == id
		}
		if !matches {
			return false
		}
	}
	return true
}

func usageReadError(result consoleRow, source, message string) {
	result["partial"] = true
	result["errors"] = append(result["errors"].([]consoleRow), consoleRow{"source": source, "error": message})
}

func usageSourceRollup(ctx context.Context, projects consoleProjects, q store.UsageRollupQuery) (result store.UsageRollup, titles map[string]store.TaskTitle, goals map[string]store.GoalTitle, err error) {
	s, err := projects.open(q.Source)
	if err != nil {
		return result, nil, nil, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	result, err = s.UsageRollups(ctx, q)
	if err != nil {
		return result, nil, nil, err
	}
	refs := usageTaskRefs(q, result)
	titles, err = s.TaskTitles(ctx, refs)
	if err != nil {
		return result, nil, nil, err
	}
	goals, err = s.GoalTitles(ctx, usageGoalIDs(q, result, refs))
	if err != nil {
		return result, nil, nil, err
	}
	for id := range goals {
		if label := reservedGoalLabel(id); label != "" {
			goals[id] = store.GoalTitle{Title: label, Reserved: true}
		}
	}
	for key := range titles {
		goalID, _, _ := strings.Cut(key, "/")
		if label := reservedGoalLabel(goalID); label != "" {
			titles[key] = store.TaskTitle{Title: label, Reserved: true}
		}
	}
	return result, titles, goals, nil
}

func usageTitleKeys(q store.UsageRollupQuery, result store.UsageRollup, dimension string) []*string {
	keys := append([]*string{}, q.Filters[dimension]...)
	for _, facet := range result.Facets[dimension] {
		keys = append(keys, facet.Value)
	}
	if q.By == dimension {
		for _, row := range result.Rows {
			keys = append(keys, row.Key)
		}
	}
	return keys
}

func usageGoalIDs(q store.UsageRollupQuery, result store.UsageRollup, refs []graph.TaskRef) []string {
	seen := map[string]bool{}
	for _, ref := range refs {
		seen[ref.GoalID] = true
	}
	for _, key := range usageTitleKeys(q, result, "goal") {
		if key != nil {
			source, goal, ok := strings.Cut(*key, "/")
			if source == q.Source && ok {
				seen[goal] = true
			}
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	return ids
}

func usageTaskRefs(q store.UsageRollupQuery, result store.UsageRollup) []graph.TaskRef {
	keys := usageTitleKeys(q, result, "task")
	refs := []graph.TaskRef{}
	seen := map[string]bool{}
	for _, key := range keys {
		if key == nil || seen[*key] {
			continue
		}
		seen[*key] = true
		source, local, _ := strings.Cut(*key, "/")
		goal, task, ok := strings.Cut(local, "/")
		if source == q.Source && ok {
			refs = append(refs, graph.TaskRef{GoalID: goal, ID: task})
		}
	}
	return refs
}

// Home quota scope is account-wide, independent of project and token filters.
func usageHomeQuota(ctx context.Context, from, to *time.Time) (quotas []store.Quota, history store.QuotaHistory, err error) {
	home, err := config.HomeDir()
	if err != nil {
		return nil, history, err
	}
	path := filepath.Join(home, "data", "core.sqlite3")
	if _, err = os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return []store.Quota{}, store.QuotaHistory{Observations: []store.QuotaObservation{}}, nil
	} else if err != nil {
		return nil, history, err
	}
	s, err := store.OpenReadOnly(path)
	if err != nil {
		return nil, history, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	quotas, err = s.Quotas(ctx)
	if err != nil {
		return nil, history, err
	}
	history, err = s.QuotaHistory(ctx, "", from, to)
	if err != nil {
		return nil, store.QuotaHistory{}, err
	}
	return quotas, history, nil
}

func mergeUsageAggregate(dst *store.UsageAggregate, src store.UsageAggregate) {
	if dst.Tokens == nil {
		dst.Tokens = map[string]store.UsageMeasure{}
		dst.HitReasons, dst.ReuseReasons = map[string]int64{}, map[string]int64{}
	}
	for key, value := range src.Tokens {
		m := dst.Tokens[key]
		m.Recorded += value.Recorded
		m.Confirmed += value.Confirmed
		m.ConfirmedN += value.ConfirmedN
		m.MissingN += value.MissingN
		m.InvalidN += value.InvalidN
		dst.Tokens[key] = m
	}
	a, b := &dst.Cache, src.Cache
	a.HitInput += b.HitInput
	a.HitCached += b.HitCached
	a.HitCount += b.HitCount
	a.ReuseSum += b.ReuseSum
	a.ReuseCount += b.ReuseCount
	a.Total += b.Total
	for key, count := range src.HitReasons {
		dst.HitReasons[key] += count
	}
	for key, count := range src.ReuseReasons {
		dst.ReuseReasons[key] += count
	}
}

func mergeUsageRollup(dst *store.UsageRollup, src store.UsageRollup) {
	mergeUsageAggregate(&dst.Total, src.Total)
	dst.Rows = append(dst.Rows, src.Rows...)
	dst.Series = append(dst.Series, src.Series...)
	if dst.Facets == nil {
		dst.Facets = map[string][]store.UsageFacet{}
	}
	for key, values := range src.Facets {
		dst.Facets[key] = append(dst.Facets[key], values...)
	}
}

func usageChoiceKey(value *string) string {
	if value == nil {
		return ""
	}
	return "v" + *value
}

func usageRollupView(result consoleRow, rollup store.UsageRollup) {
	groups, times := map[string]store.UsageRollupRow{}, map[time.Time]store.UsageAggregate{}
	for _, row := range rollup.Rows {
		key := usageChoiceKey(row.Key)
		group := groups[key]
		group.Key = row.Key
		mergeUsageAggregate(&group.UsageAggregate, row.UsageAggregate)
		groups[key] = group
	}
	for _, row := range rollup.Series {
		group := times[row.At]
		mergeUsageAggregate(&group, row.UsageAggregate)
		times[row.At] = group
	}
	rows, series := []consoleRow{}, []consoleRow{}
	for _, row := range groups {
		view := usageAggregateView(row.UsageAggregate)
		view["key"] = row.Key
		rows = append(rows, view)
	}
	sort.Slice(rows, func(i, j int) bool {
		return usageChoiceKey(rows[i]["key"].(*string)) < usageChoiceKey(rows[j]["key"].(*string))
	})
	for at, group := range times {
		view := usageAggregateView(group)
		view["at"] = at
		series = append(series, view)
	}
	sort.Slice(series, func(i, j int) bool { return series[i]["at"].(time.Time).Before(series[j]["at"].(time.Time)) })
	facets := map[string][]consoleRow{}
	for key, values := range rollup.Facets {
		counts, choices := map[string]int64{}, map[string]*string{}
		for _, value := range values {
			id := usageChoiceKey(value.Value)
			counts[id] += value.Count
			choices[id] = value.Value
		}
		facets[key] = []consoleRow{}
		for id, count := range counts {
			facets[key] = append(facets[key], consoleRow{"value": choices[id], "count": count})
		}
		sort.Slice(facets[key], func(i, j int) bool {
			return usageChoiceKey(facets[key][i]["value"].(*string)) < usageChoiceKey(facets[key][j]["value"].(*string))
		})
	}
	total := usageAggregateView(rollup.Total)
	result["total"], result["coverage"] = total, total["coverage"]
	result["rows"], result["series"], result["facets"] = rows, series, facets
}

func usageAggregateView(a store.UsageAggregate) consoleRow {
	tokens := map[string]consoleRow{}
	for _, key := range []string{"input", "cached", "output", "write_5m", "write_1h", "write", "uncached", "input_output"} {
		m := a.Tokens[key]
		tokens[key] = consoleRow{"recorded": m.Recorded, "confirmed": m.Confirmed, "confirmed_n": m.ConfirmedN, "missing_n": m.MissingN, "invalid_n": m.InvalidN}
	}
	c := a.Cache
	var hit, reuse *float64
	if c.HitCount > 0 {
		hit = new(float64(c.HitCached) / float64(c.HitInput))
	}
	if c.ReuseCount > 0 {
		reuse = new(c.ReuseSum / float64(c.ReuseCount))
	}
	return consoleRow{"tokens": tokens, "hit": hit, "reuse": reuse,
		"hit_input": c.HitInput, "hit_cached": c.HitCached, "reuse_sum": c.ReuseSum,
		"coverage": consoleRow{"total": c.Total, "hit_n": c.HitCount, "hit_m": c.Total, "reuse_n": c.ReuseCount, "reuse_m": c.Total, "tokens": tokens, "hit_reasons": a.HitReasons, "reuse_reasons": a.ReuseReasons}}
}
