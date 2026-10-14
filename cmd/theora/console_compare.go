package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func compareReportPath(path, prefix string) bool {
	return strings.HasPrefix(path, prefix) && regexp.MustCompile(`^[a-z0-9-]{1,24}$`).MatchString(strings.TrimPrefix(path, prefix))
}

func consoleCompareAPI(r *http.Request, s *store.Store, now time.Time) (any, error, int) {
	var value any
	var err error
	switch r.URL.Path {
	case "/api/compare":
		value, err = consoleCompareList(r.Context(), s, now)
	case "/api/compare/candidates":
		value, err = consoleCompareCandidates(r.Context(), s, r.URL.Query())
	default:
		value, err = consoleCompareReport(r.Context(), s, strings.TrimPrefix(r.URL.Path, "/api/compare/report/"), now)
	}
	return value, err, consoleErrorCode(err)
}

func consoleCompareList(ctx context.Context, s *store.Store, now time.Time) (consoleRow, error) {
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	for _, goal := range goals {
		if !strings.HasPrefix(goal.ID, "theora-compare-") {
			continue
		}
		report, err := consoleCompareReport(ctx, s, strings.TrimPrefix(goal.ID, "theora-compare-"), now)
		if err != nil {
			return nil, err
		}
		summary := []consoleRow{}
		for _, arm := range report["summary"].([]compareSummary) {
			summary = append(summary, consoleRow{"arm": arm.Arm, "n": arm.N, "passed": arm.Passed})
		}
		rows = append(rows, consoleRow{"id": report["id"], "goal": goal.ID, "title": goal.Title, "created_at": report["created_at"], "arms": report["arms"], "pairs": report["pairs_total"], "tasks": report["tasks"], "summary": summary})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i]["created_at"].(time.Time).After(rows[j]["created_at"].(time.Time)) })
	return consoleRow{"compares": rows}, nil
}

type compareSummary struct {
	Arm               string   `json:"arm"`
	N                 int      `json:"n"`
	Passed            int      `json:"passed"`
	R1Passed          int      `json:"r1_passed"`
	PassRate          *float64 `json:"pass_rate"`
	R1PassRate        *float64 `json:"r1_pass_rate"`
	RoundsMean        *float64 `json:"rounds_mean"`
	ImplementUncached int      `json:"implement_uncached"`
	ImplementOutput   int      `json:"implement_output"`
	WallMeanMin       *float64 `json:"wall_mean_min"`
	Findings          int      `json:"findings"`
	rounds            int
	wall              float64
}

func compareNumber(value float64, digits float64) *float64 {
	value = math.Round(value*digits) / digits
	return &value
}

func compareSummaries(names []string, ledger []store.AttemptRow) []compareSummary {
	summaries := make([]compareSummary, 0, len(names))
	for _, name := range names {
		summary := compareSummary{Arm: name}
		for _, row := range ledger {
			if row.Arm != name || !row.Finished {
				continue
			}
			summary.N++
			if row.Outcome == "passed" {
				summary.Passed++
				if row.Rounds == 1 {
					summary.R1Passed++
				}
			}
			summary.rounds += row.Rounds
			summary.wall += row.WallMin
			summary.ImplementUncached += row.Implement.Input - row.Implement.CachedInput
			summary.ImplementOutput += row.Implement.Output
			summary.Findings += row.Findings
		}
		if summary.N > 0 {
			n := float64(summary.N)
			summary.PassRate = compareNumber(float64(summary.Passed)/n, 1000)
			summary.R1PassRate = compareNumber(float64(summary.R1Passed)/n, 1000)
			summary.RoundsMean = compareNumber(float64(summary.rounds)/n, 10)
			summary.WallMeanMin = compareNumber(summary.wall/n, 10)
		}
		summaries = append(summaries, summary)
	}
	return summaries
}

func compareRule(summary []compareSummary, pairs int) any {
	if len(summary) == 0 {
		return nil
	}
	for _, arm := range summary {
		if arm.N == 0 {
			return nil
		}
	}
	first := summary[0]
	gaps, ratios := consoleRow{}, consoleRow{}
	for _, arm := range summary[1:] {
		// Use exact counts rather than the display-rounded rates.
		gap := math.Abs(float64(arm.R1Passed)/float64(arm.N)-float64(first.R1Passed)/float64(first.N)) * 100
		gaps[arm.Arm] = compareNumber(gap, 10)
		ratios[arm.Arm] = nil
		if tokens := first.ImplementUncached + first.ImplementOutput; tokens != 0 {
			ratios[arm.Arm] = float64(arm.ImplementUncached+arm.ImplementOutput) / float64(tokens)
		}
	}
	return consoleRow{"pairs": pairs, "pass_gap_points": gaps, "implement_token_ratio": ratios}
}

func consoleCompareReport(ctx context.Context, s *store.Store, id string, now time.Time) (consoleRow, error) {
	goal, err := s.Goal(ctx, "theora-compare-"+id)
	if err != nil {
		return nil, err
	}
	created, err := s.GoalCreatedAt(ctx, goal.ID)
	if err != nil {
		return nil, err
	}
	tasks, err := s.Tasks(ctx, goal.ID)
	if err != nil {
		return nil, err
	}
	ledger, err := s.AttemptLedger(ctx, created, now)
	if err != nil {
		return nil, err
	}
	ledger = slices.DeleteFunc(ledger, func(row store.AttemptRow) bool { return row.Goal != goal.ID })
	current := map[string]int{}
	for _, task := range tasks {
		current[task.ID] = task.Attempt
	}
	latest := map[string]store.AttemptRow{}
	for _, row := range ledger {
		if row.Attempt == current[row.Task] && row.Execution > latest[row.Task].Execution {
			latest[row.Task] = row
		}
	}
	arms, pairs, counts, err := compareReportTasks(ctx, s, tasks, latest)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(arms))
	for _, arm := range arms {
		names = append(names, arm["name"].(string))
	}
	summary := compareSummaries(names, ledger)
	return consoleRow{"id": id, "goal": goal.ID, "goal_seq": goal.Seq, "created_at": created, "stopped": goal.Stopped, "arms": arms, "tasks": counts, "summary": summary, "pairs": pairs, "pairs_total": len(pairs), "rule": compareRule(summary, len(pairs))}, nil
}

func compareReportTasks(ctx context.Context, s *store.Store, tasks []graph.Task, latest map[string]store.AttemptRow) ([]consoleRow, []consoleRow, consoleRow, error) {
	armsByName := map[string]consoleRow{}
	pairsByNumber := map[int]consoleRow{}
	counts := consoleRow{"total": len(tasks), "done": 0, "running": 0, "blocked": 0, "pending": 0}
	for _, task := range tasks {
		status := string(task.Status)
		if status == "ready" {
			status = "pending"
		}
		counts[status] = counts[status].(int) + 1
		if task.Compare == "" {
			continue
		}
		var meta compareTaskMeta
		if err := json.Unmarshal([]byte(task.Compare), &meta); err != nil {
			return nil, nil, nil, err
		}
		armsByName[meta.Arm] = consoleRow{"name": meta.Arm, "provider": meta.Role.Provider, "model": meta.Role.Model, "effort": meta.Role.Effort, "service_tier": meta.Role.ServiceTier}
		pair := pairsByNumber[meta.Pair]
		if pair == nil {
			var err error
			pair, err = compareSourceLabel(ctx, s, meta)
			if err != nil {
				return nil, nil, nil, err
			}
			pairsByNumber[meta.Pair] = pair
		}
		pair["arms"].(consoleRow)[meta.Arm] = compareCell(task, latest[task.ID])
	}
	names := make([]string, 0, len(armsByName))
	for name := range armsByName {
		names = append(names, name)
	}
	slices.Sort(names)
	arms := []consoleRow{}
	for _, name := range names {
		arms = append(arms, armsByName[name])
	}
	numbers := make([]int, 0, len(pairsByNumber))
	for number := range pairsByNumber {
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)
	pairs := []consoleRow{}
	for _, number := range numbers {
		pairs = append(pairs, pairsByNumber[number])
	}
	return arms, pairs, counts, nil
}

func compareSourceLabel(ctx context.Context, s *store.Store, meta compareTaskMeta) (consoleRow, error) {
	pair := consoleRow{"pair": meta.Pair, "source": meta.Source, "source_title": meta.Source, "source_seq": nil, "arms": consoleRow{}}
	ref, err := taskReference(meta.Source)
	if err != nil {
		return nil, err
	}
	task, err := s.Task(ctx, ref)
	if errors.Is(err, store.ErrTaskNotFound) {
		return pair, nil
	}
	if err != nil {
		return nil, err
	}
	goal, err := s.Goal(ctx, ref.GoalID)
	if err != nil {
		return nil, err
	}
	pair["source_title"], pair["source_seq"] = task.Title, consoleRow{"goal": goal.Seq, "task": task.Seq}
	return pair, nil
}

func compareCell(task graph.Task, row store.AttemptRow) consoleRow {
	cell := consoleRow{"task": task.ID, "status": task.Status, "attempt": task.Attempt, "execution": row.Execution, "finished": row.Finished, "questions": row.Questions}
	if row.Finished {
		cell["outcome"], cell["rounds"], cell["findings"] = row.Outcome, row.Rounds, row.Findings
		cell["implement_uncached"], cell["implement_output"], cell["wall_min"] = row.Implement.Input-row.Implement.CachedInput, row.Implement.Output, row.WallMin
	}
	return cell
}

func consoleCompareCandidates(ctx context.Context, s *store.Store, query url.Values) (consoleRow, error) {
	page := 1
	if text := query.Get("page"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			return nil, consoleInvalid("page must be a positive integer")
		}
		page = n
	}
	_, rows, tasks, err := consoleTasks(ctx, s)
	if err != nil {
		return nil, err
	}
	candidates := map[string]bool{}
	for _, task := range tasks {
		if task.Status != graph.Done {
			continue
		}
		_, _, err := compareOriginal(ctx, s, task)
		var invalid *compareInputError
		if errors.As(err, &invalid) {
			continue
		}
		if err != nil {
			return nil, err
		}
		candidates[task.GoalID+"/"+task.ID] = true
	}
	selected := []consoleRow{}
	q := strings.ToLower(query.Get("q"))
	for _, row := range rows {
		source := row["goal"].(string) + "/" + row["id"].(string)
		text := fmt.Sprint(row["goal"], " ", row["id"], " ", row["title"], " ", row["spec"])
		if candidates[source] && strings.Contains(strings.ToLower(text), q) {
			selected = append(selected, row)
		}
	}
	sort.SliceStable(selected, func(i, j int) bool { return selected[i]["updated_at"].(string) > selected[j]["updated_at"].(string) })
	total, start := len(selected), len(selected)
	if page <= total/50+1 {
		start = min((page-1)*50, total)
	}
	result, err := compareCandidatePage(ctx, s, selected[start:min(start+50, total)])
	return consoleRow{"rows": result, "total": total, "page": page}, err
}

func compareCandidatePage(ctx context.Context, s *store.Store, rows []consoleRow) ([]consoleRow, error) {
	result := []consoleRow{}
	for _, row := range rows {
		ref := graph.TaskRef{GoalID: row["goal"].(string), ID: row["id"].(string)}
		runs, err := s.Runs(ctx, ref, nil)
		if err != nil {
			return nil, err
		}
		var at time.Time
		for _, run := range runs {
			if run.Stage == "merge" && run.Status == "succeeded" {
				at = run.FinishedAt
			}
		}
		result = append(result, consoleRow{"goal": row["goal"], "goal_seq": row["goal_seq"], "id": row["id"], "seq": row["seq"], "title": row["title"], "touches": len(row["touches"].([]string)), "merged_at": at})
	}
	return result, nil
}

func (c *consoleControl) addConsoleGoal(ctx context.Context, path string, data []byte, s *store.Store) (consoleRow, int, error) {
	if path == "/compare/add" {
		return c.compareAdd(ctx, data, s)
	}
	return c.goal(ctx, data, s)
}

func (c *consoleControl) compareAdd(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var plan comparePlan
	if err := decodeConsole(data, &plan); err != nil {
		return nil, 400, err
	}
	cfg, err := config.Load(filepath.Join(c.project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, 500, err
	}
	var catalogErr error
	catalog := func(role config.Role) (map[string]int, error) {
		windows := map[string]int{}
		seen := map[string]bool{}
		for _, entry := range role.Entries() {
			if seen[entry.Provider] {
				continue
			}
			seen[entry.Provider] = true
			list, err := c.queryModels(ctx, entry.Provider)
			if err != nil {
				catalogErr = err
				return nil, err
			}
			for model, window := range list.Catalog {
				windows[model] = window
			}
		}
		return windows, nil
	}
	c.modelMu.Lock()
	code, err := addComparePlan(ctx, s, plan, data, cfg, io.Discard, c.wake, catalog, slog.Default())
	c.modelMu.Unlock()
	if err != nil {
		return nil, compareAddCode(code, err, catalogErr), err
	}
	return consoleRow{"goal": "theora-compare-" + plan.ID, "pairs": len(plan.Tasks), "tasks": len(plan.Tasks) * len(plan.Arms)}, 200, nil
}

func compareAddCode(code int, err, catalogErr error) int {
	var duplicate *compareIDError
	var constraint interface{ Code() int }
	if errors.As(err, &duplicate) {
		return 409
	}
	if errors.As(err, &constraint) && (constraint.Code() == 1555 || constraint.Code() == 2067) {
		return 409
	}
	if catalogErr != nil {
		return 502
	}
	if code == 2 {
		return 400
	}
	return 500
}
