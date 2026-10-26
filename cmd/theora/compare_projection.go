package main

import (
	"encoding/json"
	"math"
	"slices"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type compareTaskIndex struct {
	arms   []consoleRow
	counts consoleRow
	pairs  []comparePair
	grader engine.Role
}

type comparePair struct {
	number int
	source string
	ref    graph.TaskRef
	tasks  []compareIndexedTask
}

type compareIndexedTask struct {
	task graph.Task
	meta compareTaskMeta
}

func indexCompareTasks(tasks []graph.Task) (compareTaskIndex, error) {
	index := compareTaskIndex{
		arms: []consoleRow{}, pairs: []comparePair{},
		counts: consoleRow{"total": len(tasks), "done": 0, "running": 0, "paused": 0, "blocked": 0, "pending": 0},
	}
	armsByName := map[string]consoleRow{}
	pairsByNumber := map[int]*comparePair{}
	for _, task := range tasks {
		status := string(task.Status)
		if status == "ready" {
			status = "pending"
		}
		index.counts[status] = index.counts[status].(int) + 1
		if task.Compare == "" {
			continue
		}
		var meta compareTaskMeta
		if err := json.Unmarshal([]byte(task.Compare), &meta); err != nil {
			return compareTaskIndex{}, err
		}
		armsByName[meta.Arm] = consoleRow{"name": meta.Arm, "provider": meta.Role.Provider, "model": meta.Role.Model, "effort": meta.Role.Effort, "service_tier": meta.Role.ServiceTier, "implementer": compareRoleRow(meta.Role), "reviewer": compareRoleRow(meta.Reviewer), "without": meta.Without, "contracts": meta.Contracts}
		index.grader = meta.Grader
		pair := pairsByNumber[meta.Pair]
		if pair == nil {
			ref, err := taskReference(meta.Source)
			if err != nil {
				return compareTaskIndex{}, err
			}
			pair = &comparePair{number: meta.Pair, source: meta.Source, ref: ref}
			pairsByNumber[meta.Pair] = pair
		}
		pair.tasks = append(pair.tasks, compareIndexedTask{task: task, meta: meta})
	}
	names := make([]string, 0, len(armsByName))
	for name := range armsByName {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		index.arms = append(index.arms, armsByName[name])
	}
	numbers := make([]int, 0, len(pairsByNumber))
	for number := range pairsByNumber {
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)
	for _, number := range numbers {
		index.pairs = append(index.pairs, *pairsByNumber[number])
	}
	return index, nil
}

type compareSummary struct {
	Arm               string         `json:"arm"`
	N                 int            `json:"n"`
	Passed            int            `json:"passed"`
	GradePassed       int            `json:"grade_passed"`
	GradeBlocking     int            `json:"grade_blocking"`
	R1Passed          int            `json:"r1_passed"`
	RoundsMean        *float64       `json:"rounds_mean"`
	Questions         int            `json:"questions"`
	Outcomes          map[string]int `json:"outcomes"`
	Findings          int            `json:"findings"`
	CauseUnresolved   int            `json:"cause_unresolved"`
	CauseTotal        int            `json:"cause_total"`
	ImplementUncached int            `json:"implement_uncached"`
	ImplementOutput   int            `json:"implement_output"`
	ReviewUncached    int            `json:"review_uncached"`
	ReviewOutput      int            `json:"review_output"`
	OtherUncached     int            `json:"other_uncached"`
	OtherOutput       int            `json:"other_output"`
	CacheRate         *float64       `json:"cache_rate"`
	ImplementMeanMin  *float64       `json:"implement_mean_min"`
	ReviewMeanMin     *float64       `json:"review_mean_min"`
	GateMeanMin       *float64       `json:"gate_mean_min"`
	WallMeanMin       *float64       `json:"wall_mean_min"`
	Lanes             int            `json:"lanes"`
	LinesMedian       *float64       `json:"lines_median"`
	GradeUncached     int            `json:"grade_uncached"`
	GradeOutput       int            `json:"grade_output"`
}

func compareRoleRow(role engine.Role) consoleRow {
	fallback := []consoleRow{}
	for _, target := range role.Fallback {
		fallback = append(fallback, consoleRow{"provider": target.Provider, "model": target.Model, "effort": target.Effort, "service_tier": target.ServiceTier})
	}
	return consoleRow{"provider": role.Provider, "model": role.Model, "effort": role.Effort, "service_tier": role.ServiceTier, "fallback": fallback}
}

func compareNumber(value float64, digits float64) *float64 {
	value = math.Round(value*digits) / digits
	return &value
}

func compareMedian(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	slices.Sort(values)
	mid := len(values) / 2
	if len(values)%2 != 0 {
		return &values[mid]
	}
	value := (values[mid-1] + values[mid]) / 2
	return &value
}

func compareSummaries(names []string, ledger []store.AttemptRow) []compareSummary {
	summaries := make([]compareSummary, 0, len(names))
	for _, name := range names {
		s := compareSummary{Arm: name, Outcomes: map[string]int{}}
		var rounds, impl, review, gate, wall float64
		var input, cached int
		var lines []float64
		for _, row := range ledger {
			if row.Arm != name || !row.Finished {
				continue
			}
			s.N++
			if row.Outcome == "passed" {
				s.Passed++
				if row.Rounds == 1 {
					s.R1Passed++
				}
			} else {
				s.Outcomes[row.Outcome]++
			}
			if row.GradeVerdict == "pass" {
				s.GradePassed++
			}
			s.GradeBlocking += row.GradeBlocking
			s.Questions += row.Questions
			s.Findings += row.Findings
			s.CauseTotal += row.CauseFixed
			s.CauseUnresolved += row.CauseUnresolved
			s.ImplementUncached += row.Implement.Input - row.Implement.CachedInput
			s.ImplementOutput += row.Implement.Output
			s.ReviewUncached += row.Review.Input - row.Review.CachedInput
			s.ReviewOutput += row.Review.Output
			s.OtherUncached += row.Other.Input - row.Other.CachedInput
			s.OtherOutput += row.Other.Output
			s.GradeUncached += row.Grade.Input - row.Grade.CachedInput
			s.GradeOutput += row.Grade.Output
			for _, usage := range []store.Usage{row.Implement, row.Review, row.Other} {
				input += usage.Input
				cached += usage.CachedInput
			}
			rounds += float64(row.Rounds)
			impl += row.ImplementMin
			review += row.ReviewMin
			gate += row.GateMin
			wall += row.WallMin
			s.Lanes += row.Lanes
			if row.GradeLines != nil {
				lines = append(lines, float64(*row.GradeLines))
			}
		}
		if s.N > 0 {
			n := float64(s.N)
			s.RoundsMean = compareNumber(rounds/n, 10)
			s.ImplementMeanMin = compareNumber(impl/n, 10)
			s.ReviewMeanMin = compareNumber(review/n, 10)
			s.GateMeanMin = compareNumber(gate/n, 10)
			s.WallMeanMin = compareNumber(wall/n, 10)
		}
		if input != 0 {
			rate := float64(cached) / float64(input)
			s.CacheRate = &rate
		}
		s.LinesMedian = compareMedian(lines)
		summaries = append(summaries, s)
	}
	return summaries
}

func compareTokens(row store.AttemptRow) int {
	return row.Implement.Input - row.Implement.CachedInput + row.Implement.Output + row.Review.Input - row.Review.CachedInput + row.Review.Output + row.Other.Input - row.Other.CachedInput + row.Other.Output
}

func compareGradeRank(verdict string) int {
	switch verdict {
	case "pass":
		return 2
	case "changes_requested":
		return 1
	}
	return 0
}

func comparePaired(index compareTaskIndex, latest map[string]store.AttemptRow) []consoleRow {
	result := []consoleRow{}
	if len(index.arms) == 0 {
		return result
	}
	base := index.arms[0]["name"].(string)
	for _, arm := range index.arms[1:] {
		name := arm["name"].(string)
		var rounds, wall, tokens []float64
		var baseTotal, armTotal, better, equal, worse int
		for _, pair := range index.pairs {
			rows := map[string]store.AttemptRow{}
			for _, entry := range pair.tasks {
				rows[entry.meta.Arm] = latest[entry.task.ID]
			}
			a, b := rows[base], rows[name]
			if !a.Finished || !b.Finished {
				continue
			}
			switch d := compareGradeRank(b.GradeVerdict) - compareGradeRank(a.GradeVerdict); {
			case d > 0:
				better++
			case d < 0:
				worse++
			default:
				equal++
			}
			rounds = append(rounds, float64(b.Rounds-a.Rounds))
			wall = append(wall, b.WallMin-a.WallMin)
			at, bt := compareTokens(a), compareTokens(b)
			baseTotal += at
			armTotal += bt
			tokens = append(tokens, float64(bt-at))
		}
		var ratio *float64
		if baseTotal != 0 {
			value := float64(armTotal) / float64(baseTotal)
			ratio = &value
		}
		result = append(result, consoleRow{"arm": name, "n": len(rounds), "better": better, "equal": equal, "worse": worse, "rounds_delta": compareMedian(rounds), "wall_delta": compareMedian(wall), "tokens_delta": compareMedian(tokens), "token_ratio": ratio})
	}
	return result
}
