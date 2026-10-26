package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type compareListReader interface {
	Goals(context.Context) ([]graph.Goal, error)
	GoalCreatedAt(context.Context, string) (time.Time, error)
	Tasks(context.Context, string) ([]graph.Task, error)
	AttemptLedger(context.Context, time.Time, time.Time) ([]store.AttemptRow, error)
}

type compareListGoal struct {
	goal    graph.Goal
	created time.Time
	index   compareTaskIndex
}

func consoleCompareList(ctx context.Context, s compareListReader, now time.Time) (consoleRow, error) {
	goals, since, err := readCompareListGoals(ctx, s, now)
	if err != nil {
		return nil, err
	}
	windows := map[string]time.Time{}
	for _, goal := range goals {
		windows[goal.goal.ID] = goal.created
	}
	byGoal := map[string][]store.AttemptRow{}
	if len(goals) > 0 {
		ledger, err := s.AttemptLedger(ctx, since, now)
		if err != nil {
			return nil, err
		}
		for _, row := range ledger {
			created, ok := windows[row.Goal]
			if ok && !row.FirstRun.Before(created) && !row.FirstRun.After(now) {
				byGoal[row.Goal] = append(byGoal[row.Goal], row)
			}
		}
	}
	rows := make([]consoleRow, 0, len(goals))
	for _, goal := range goals {
		rows = append(rows, compareListRow(goal, byGoal[goal.goal.ID]))
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i]["created_at"].(time.Time).After(rows[j]["created_at"].(time.Time)) })
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return consoleRow{"compares": rows}, nil
}

func readCompareListGoals(ctx context.Context, s compareListReader, now time.Time) ([]compareListGoal, time.Time, error) {
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	selected := []compareListGoal{}
	since := now
	for _, goal := range goals {
		if !strings.HasPrefix(goal.ID, "theora-compare-") {
			continue
		}
		created, err := s.GoalCreatedAt(ctx, goal.ID)
		if err != nil {
			return nil, time.Time{}, err
		}
		if created.After(now) {
			return nil, time.Time{}, fmt.Errorf("attempt ledger: since must not follow until")
		}
		tasks, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			return nil, time.Time{}, err
		}
		index, err := indexCompareTasks(tasks)
		if err != nil {
			return nil, time.Time{}, err
		}
		selected = append(selected, compareListGoal{goal: goal, created: created, index: index})
		if created.Before(since) {
			since = created
		}
	}
	return selected, since, nil
}

func compareListRow(goal compareListGoal, ledger []store.AttemptRow) consoleRow {
	names := make([]string, 0, len(goal.index.arms))
	for _, arm := range goal.index.arms {
		names = append(names, arm["name"].(string))
	}
	summary := []consoleRow{}
	for _, arm := range compareSummaries(names, ledger) {
		summary = append(summary, consoleRow{"arm": arm.Arm, "n": arm.N, "passed": arm.Passed, "grade_passed": arm.GradePassed})
	}
	return consoleRow{"id": strings.TrimPrefix(goal.goal.ID, "theora-compare-"), "goal": goal.goal.ID, "title": goal.goal.Title, "created_at": goal.created, "arms": goal.index.arms, "pairs": len(goal.index.pairs), "tasks": goal.index.counts, "summary": summary}
}
