package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type consoleLandingCheck struct {
	run       store.Run
	goal, fix string
	request   int64
}

func consoleLandingInbox(ctx context.Context, s *store.Store, d *consoleData) error {
	requests, err := s.PendingChecks(ctx)
	if err != nil {
		return err
	}
	pending := map[int64]bool{}
	for _, request := range requests {
		pending[request.Seq] = true
	}
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: store.CheckGoal, ID: store.CheckTask}, nil)
	if err != nil {
		return err
	}
	latest := map[string]consoleLandingCheck{}
	fixes := map[string]bool{}
	for _, run := range runs {
		check, err := consoleLandingNotes(ctx, s, run)
		if err != nil {
			return err
		}
		if check.fix != "" {
			fixes[check.fix] = true
		}
		if check.request == 0 || pending[check.request] {
			continue
		}
		if run.Status == "succeeded" || (run.Status == "failed" && run.Failure != graph.Interrupted) {
			latest[check.goal] = check
		}
	}
	ordered := make([]consoleLandingCheck, 0, len(latest))
	for _, check := range latest {
		ordered = append(ordered, check)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].run.ID < ordered[j].run.ID })
	for _, check := range ordered {
		if err := consoleLandingRow(ctx, s, d, check, fixes[check.goal]); err != nil {
			return err
		}
	}
	return nil
}

func consoleLandingNotes(ctx context.Context, s *store.Store, run store.Run) (consoleLandingCheck, error) {
	check := consoleLandingCheck{run: run}
	events, err := s.Events(ctx, run.ID)
	if err != nil {
		return check, err
	}
	for _, event := range events {
		var note struct {
			Goal    string `json:"landing_check"`
			Request int64  `json:"request"`
			Fix     string `json:"fix_goal"`
		}
		if event.Kind != "note" || json.Unmarshal([]byte(event.Payload), &note) != nil {
			continue
		}
		if note.Goal != "" {
			check.goal, check.request = note.Goal, note.Request
		}
		if note.Fix != "" {
			check.fix = note.Fix
		}
	}
	return check, nil
}

func consoleLandingRow(ctx context.Context, s *store.Store, d *consoleData, check consoleLandingCheck, repeated bool) error {
	tasks, err := s.Tasks(ctx, check.goal)
	if err != nil {
		return err
	}
	if len(tasks) == 0 {
		return nil
	}
	for _, task := range tasks {
		if task.Status != graph.Done {
			return nil
		}
	}
	goal, err := s.Goal(ctx, check.goal)
	if err != nil {
		return err
	}
	row := consoleRow{"kind": "landing_check", "title": goal.Title, "run": check.run.ID,
		"key": fmt.Sprintf("landing-check:%s:%d", check.goal, check.run.ID), "at": check.run.FinishedAt}
	parts, err := consoleLandingText(ctx, s, row, check, repeated)
	if err != nil {
		return err
	}
	if len(parts) > 0 {
		parts = append(parts, fmt.Sprintf(".theora/evidence/%s/check-%d/", check.goal, check.run.ID))
		row["text"] = strings.Join(parts, " · ")
		d.Inbox = append(d.Inbox, row)
	}
	return nil
}

func consoleLandingText(ctx context.Context, s *store.Store, row consoleRow, check consoleLandingCheck, repeated bool) ([]string, error) {
	var result struct {
		Items []struct{ Item, Result string }
		Error string
	}
	if err := json.Unmarshal([]byte(check.run.Result), &result); err != nil {
		return nil, err
	}
	locale := lang.Current()
	parts := []string{}
	if check.run.Status != "succeeded" {
		reason := strings.SplitN(result.Error, "\n", 2)[0]
		if reason == "" {
			reason = string(check.run.Failure)
		}
		parts = append(parts, fmt.Sprintf(lang.Text(locale, "착륙 확인을 실행하지 못했습니다: %s"), reason))
	} else {
		failed, manual := 0, []string{}
		for _, item := range result.Items {
			if item.Result == "fail" {
				failed++
			}
			if item.Result == "manual" {
				manual = append(manual, item.Item)
			}
		}
		if failed > 0 {
			text, err := consoleLandingFailure(ctx, s, row, check, repeated, failed)
			if err != nil {
				return nil, err
			}
			parts = append(parts, text)
		}
		if len(manual) > 0 {
			text := fmt.Sprintf(lang.Text(locale, "직접 볼 것: %s"), strings.Join(manual[:min(3, len(manual))], ", "))
			if len(manual) > 3 {
				text += fmt.Sprintf(lang.Text(locale, "(외 %d개)"), len(manual)-3)
			}
			parts = append(parts, text)
		}
	}
	return parts, nil
}

func consoleLandingFailure(ctx context.Context, s *store.Store, row consoleRow, check consoleLandingCheck, repeated bool, failed int) (string, error) {
	locale := lang.Current()
	if repeated {
		return fmt.Sprintf(lang.Text(locale, "다시 실패 %d개 · 직접 확인이 필요합니다"), failed), nil
	}
	if check.fix == "" {
		return fmt.Sprintf(lang.Text(locale, "실패 %d개"), failed) + " · " + lang.Text(locale, "수정 Goal을 등록하지 못했습니다"), nil
	}
	fix, err := s.Goal(ctx, check.fix)
	if err != nil {
		return "", err
	}
	row["goal"], row["task"] = check.fix, "fix"
	return fmt.Sprintf(lang.Text(locale, "실패 %d개 · 수정 Goal %d를 등록했습니다"), failed, fix.Seq), nil
}
