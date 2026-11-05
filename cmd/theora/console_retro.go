package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleRetroRoutes() []consoleRoute {
	return []consoleRoute{{match: func(path string) bool {
		id, ok := strings.CutPrefix(path, "/api/retro-card/")
		return ok && id != "" && !strings.Contains(id, "/")
	}, method: http.MethodGet, fetchSite: true, api: func(r *http.Request, _ *store.Store, project string) (any, error, int) {
		request, id, _, err := consoleDetailRequest(r)
		if err != nil {
			return nil, err, http.StatusBadRequest
		}
		if request.URL.RawQuery != "" {
			return nil, consoleInvalid("unexpected detail query parameter"), http.StatusBadRequest
		}
		source, err := consoleProjectSources(project).resolve(id)
		if err != nil {
			return nil, err, http.StatusBadRequest
		}
		if source.Error != "" {
			return nil, errors.New(source.Error), http.StatusInternalServerError
		}
		cards, err := engine.ReadRetroCards(source.Path, nil)
		if err != nil {
			return nil, err, http.StatusInternalServerError
		}
		for _, card := range cards {
			if card.ID == strings.TrimPrefix(request.URL.Path, "/api/retro-card/") && card.Status == "open" {
				return consoleRow{"id": card.ID, "source": card.Source}, nil, http.StatusOK
			}
		}
		return nil, errors.New("not found"), http.StatusNotFound
	}}}
}

func consoleRetroWriteRoutes() []consoleRoute {
	body := consoleRouteBody{media: "application/json", limit: 64 * 1024}
	return []consoleRoute{
		consolePostRoute("/retro/run", true, true, body, func(c *consoleControl, ctx context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.retroRun(ctx, data, target)
		}),
		consolePostRoute("/settings/retro", true, false, body, func(c *consoleControl, _ context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.retroSettings(data, target)
		}),
	}
}

func consoleRetroInbox(d *consoleData, project, repo string) error {
	cards, err := engine.ReadRetroCards(project, func(name string, err error) { slog.Warn("ignore invalid retro card", "file", name, "error", err) })
	if err != nil {
		return err
	}
	labels := lang.All("문제")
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
			for _, label := range labels {
				if text, ok := strings.CutPrefix(line, "**"+label+".** "); ok {
					problem = text
					break
				}
			}
			if problem != "" {
				break
			}
		}
		d.Inbox = append(d.Inbox, consoleRow{"kind": "retro", "id": c.ID, "title": c.Title, "text": problem, "url": url})
	}
	return nil
}

func consoleSettingsView(ctx context.Context, s *store.Store, project string, now time.Time, profiles bool) (consoleRow, error) {
	if profiles {
		refreshProfiles(ctx, project, accountProfileURLs)
	}
	value, err := consoleSettings(project)
	if err == nil {
		value["retro"], err = consoleRetroSettings(ctx, s, value["retro"].(config.Retro), value["retro_configured"].(bool), now)
		delete(value, "retro_configured")
	}
	return value, err
}

func consoleRetroSettings(ctx context.Context, s *store.Store, retro config.Retro, configured bool, now time.Time) (consoleRow, error) {
	history, runs, err := engine.RetroHistory(ctx, s)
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

func (c *consoleControl) retroSettings(data []byte, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		Revision string       `json:"revision"`
		Retro    config.Retro `json:"retro"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	revision, err := config.SaveRetro(settingsPath(), input.Retro, input.Revision)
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
		c.wakeEngine(c.home, target.Wake)
	}
	return consoleRow{"previous_revision": input.Revision, "revision": revision}, code, err
}

func (c *consoleControl) retroRun(ctx context.Context, data []byte, target consoleTarget) (consoleRow, int, error) {
	if err := decodeConsole(data, &struct{}{}); err != nil {
		return nil, 400, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg, err := config.Load(projectConfigPath(c.home))
	if err != nil {
		return nil, 500, err
	}
	if cfg.Roles.Retro.Provider == "" {
		return nil, 409, errors.New(lang.Text(lang.Current(), "역할 미설정"))
	}
	runs, err := target.Store.OpenRuns(ctx, graph.TaskRef{GoalID: store.RetroGoal, ID: store.RetroTask})
	if err != nil {
		return nil, 500, err
	}
	if len(runs) > 0 {
		return nil, 409, errors.New(lang.Text(lang.Current(), "실행 중"))
	}
	dir := filepath.Join(target.Path, ".theora", "retro")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, 500, err
	}
	if err := os.WriteFile(filepath.Join(dir, "run-now"), nil, 0600); err != nil {
		return nil, 500, err
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{}, 200, nil
}
