package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleRetroInbox(d *consoleData, project, repo string) error {
	cards, err := engine.ReadRetroCards(project, func(name string, err error) { slog.Warn("ignore invalid retro card", "file", name, "error", err) })
	if err != nil {
		return err
	}
	for _, c := range cards {
		if c.Status != "open" {
			continue
		}
		url := ""
		if c.Issue > 0 && repo != "" {
			url = fmt.Sprintf("%s/issues/%d", strings.TrimRight(repo, "/"), c.Issue)
		}
		problem := ""
		for _, line := range strings.Split(c.Body, "\n") {
			if strings.HasPrefix(line, "**문제.** ") {
				problem = strings.TrimPrefix(line, "**문제.** ")
				break
			}
		}
		d.Inbox = append(d.Inbox, consoleRow{"kind": "retro", "id": c.ID, "title": c.Title, "text": problem, "url": url, "source": c.Source})
	}
	return nil
}

func consoleRetroMetrics(r *http.Request, s *store.Store, project string, now time.Time) (any, error) {
	days := map[string]int{"1d": 1, "7d": 7, "30d": 30}[r.URL.Query().Get("since")]
	if days == 0 {
		return nil, consoleInvalid("since must be 1d, 7d or 30d")
	}
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, err
	}
	metrics, err := s.RetroMetrics(r.Context(), now.Add(-time.Duration(days)*24*time.Hour), now, cfg.Limits.SharedPaths)
	if err != nil {
		return nil, err
	}
	links, err := consoleRetroLinks(r.Context(), s, metrics)
	return struct {
		store.Metrics
		Links map[int64]string `json:"run_links"`
	}{metrics, links}, err
}

func consoleRetroLinks(ctx context.Context, s *store.Store, metrics store.Metrics) (map[int64]string, error) {
	links := map[int64]string{}
	for _, metric := range metrics.Values {
		for _, id := range metric.Runs {
			links[id] = ""
		}
	}
	if len(links) == 0 {
		return links, nil
	}
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, err
	}
	for _, goal := range goals {
		if strings.HasPrefix(goal.ID, "theora-") {
			continue
		}
		tasks, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			return nil, err
		}
		for _, task := range tasks {
			runs, err := s.Runs(ctx, graph.TaskRef{GoalID: goal.ID, ID: task.ID}, nil)
			if err != nil {
				return nil, err
			}
			for _, run := range runs {
				if _, ok := links[run.ID]; ok {
					links[run.ID] = fmt.Sprintf("/task/%s/%s?run=%d", url.PathEscape(goal.ID), url.PathEscape(task.ID), run.ID)
				}
			}
		}
	}
	return links, nil
}

func consoleRetroHistory(ctx context.Context, s *store.Store) ([]engine.RetroRun, []store.Run, error) {
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: store.RetroGoal, ID: store.RetroTask}, nil)
	if err != nil {
		return nil, nil, err
	}
	history := []engine.RetroRun{}
	for _, run := range runs {
		events, err := s.Events(ctx, run.ID)
		if err != nil {
			return nil, nil, err
		}
		var trigger engine.RetroTrigger
		for _, event := range events {
			if event.Kind != "note" {
				continue
			}
			var note engine.RetroTrigger
			if json.Unmarshal([]byte(event.Payload), &note) == nil && note.Trigger != "" {
				trigger = note
				break
			}
		}
		history = append(history, engine.RetroRun{Started: run.StartedAt, Finished: run.FinishedAt, Status: run.Status, Trigger: trigger})
	}
	return history, runs, nil
}

func consoleSettingsView(ctx context.Context, s *store.Store, project string, now time.Time) (consoleRow, error) {
	value, err := consoleSettings(ctx, project)
	if err == nil {
		value["retro"], err = consoleRetroSettings(ctx, s, value["retro"].(config.Retro), value["retro_configured"].(bool), now)
		delete(value, "retro_configured")
	}
	return value, err
}

func consoleRetroSettings(ctx context.Context, s *store.Store, retro config.Retro, configured bool, now time.Time) (consoleRow, error) {
	history, runs, err := consoleRetroHistory(ctx, s)
	if err != nil {
		return nil, err
	}
	var next any
	if configured {
		_, at := engine.RetroDue(now, history, retro.Every, retro.At, time.Local)
		if !at.IsZero() {
			next = at
		}
	}
	var last any
	running := false
	for i, run := range runs {
		if run.Status == "running" {
			running = true
			continue
		}
		var result struct {
			Cards []json.RawMessage `json:"cards"`
		}
		if run.Result != "" {
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				return nil, fmt.Errorf("read retro run %d result: %w", run.ID, err)
			}
		}
		last = consoleRow{"id": run.ID, "started_at": run.StartedAt, "finished_at": run.FinishedAt, "status": run.Status, "trigger": history[i].Trigger.Trigger, "cards": len(result.Cards), "failure": run.Failure}
	}
	return consoleRow{"every": retro.Every, "at": retro.At, "configured": configured, "next": next, "last": last, "running": running}, nil
}

func (c *consoleControl) retroSettings(data []byte) (consoleRow, int, error) {
	var input struct {
		Revision string       `json:"revision"`
		Retro    config.Retro `json:"retro"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	revision, err := config.SaveRetro(filepath.Join(c.project, ".theora", "config", "theora.json"), input.Retro, input.Revision)
	code := 200
	if err != nil {
		code = 400
	}
	if errors.Is(err, config.ErrConfigChanged) {
		code = 409
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		code = 500
	}
	if err == nil {
		c.wakeSettings(c.wake)
	}
	return consoleRow{"revision": revision}, code, err
}

func (c *consoleControl) retroRun(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	if err := decodeConsole(data, &struct{}{}); err != nil {
		return nil, 400, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg, err := config.Load(filepath.Join(c.project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, 500, err
	}
	if cfg.Roles.Retro.Provider == "" {
		return nil, 409, errors.New("역할 미설정")
	}
	runs, err := s.OpenRuns(ctx, graph.TaskRef{GoalID: store.RetroGoal, ID: store.RetroTask})
	if err != nil {
		return nil, 500, err
	}
	if len(runs) > 0 {
		return nil, 409, errors.New("실행 중")
	}
	dir := filepath.Join(c.project, ".theora", "retro")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, 500, err
	}
	if err := os.WriteFile(filepath.Join(dir, "run-now"), nil, 0600); err != nil {
		return nil, 500, err
	}
	c.wakeSettings(c.wake)
	return consoleRow{}, 200, nil
}
