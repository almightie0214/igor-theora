package main

import (
	"encoding/json"
	"math"
	"slices"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type compareTaskIndex struct {
	arms   []consoleRow
	counts consoleRow
	pairs  []comparePair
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
		armsByName[meta.Arm] = consoleRow{"name": meta.Arm, "provider": meta.Role.Provider, "model": meta.Role.Model, "effort": meta.Role.Effort, "service_tier": meta.Role.ServiceTier}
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
