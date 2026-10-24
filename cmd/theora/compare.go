package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type comparePlan struct {
	ID    string                     `json:"id"`
	Arms  map[string]json.RawMessage `json:"arms"`
	Tasks []string                   `json:"tasks"`
}

type compareTaskMeta struct {
	Source string      `json:"source"`
	Pair   int         `json:"pair"`
	Base   string      `json:"base"`
	Arm    string      `json:"arm"`
	Role   engine.Role `json:"role"`
}

// compare add is issue-free, so it does not go through the ordinary DB commands.
func databaseWithCompare(ctx context.Context, a arguments, cfg config.Config, cwd string, out io.Writer, logger *slog.Logger) (int, error) {
	if a.command == "compare add" {
		return compareAddCommand(ctx, a, cfg, cwd, out, logger)
	}
	return databaseCommand(ctx, a, cfg.Project.Path, cwd, out)
}

func compareAddCommand(ctx context.Context, a arguments, cfg config.Config, cwd string, out io.Writer, logger *slog.Logger) (code int, err error) {
	path := a.values[0]
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 1, fmt.Errorf("read compare plan: %w", err)
	}
	s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if err != nil && code == 0 {
			code = 1
		}
	}()
	p := newFileProvider(cfg.Project.Path, logger)
	p.setKeepAlive(cfg.Cache.KeepAlive)
	catalog := func(role config.Role) (map[string]map[string]int, error) {
		return runRoleCatalog(ctx, config.Roles{Implementer: role}, cfg.Models, liveRoleWindows(ctx, func(provider string) (*codex.Client, error) {
			return p.client(ctx, provider)
		}), logger)
	}
	return addCompare(ctx, s, data, cfg, out, a.wakeAt, catalog, logger)
}

func parseComparePlan(data []byte, cfg config.Config) (comparePlan, map[string]config.Role, error) {
	var plan comparePlan
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan); err != nil {
		return plan, nil, fmt.Errorf("compare plan: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return plan, nil, fmt.Errorf("compare plan must contain exactly one JSON object")
	}
	lists, err := validateComparePlan(plan, cfg)
	return plan, lists, err
}

func validateComparePlan(plan comparePlan, cfg config.Config) (map[string]config.Role, error) {
	if !regexp.MustCompile(`^[a-z0-9-]{1,24}$`).MatchString(plan.ID) {
		return nil, fmt.Errorf("compare id must match [a-z0-9-]{1,24}")
	}
	if len(plan.Arms) < 2 {
		return nil, fmt.Errorf("compare needs at least 2 arms")
	}
	if cfg.Limits.MaxParallelTasks < len(plan.Arms) {
		return nil, fmt.Errorf("compare needs max_parallel_tasks >= %d", len(plan.Arms))
	}
	if len(plan.Tasks) == 0 {
		return nil, fmt.Errorf("compare needs at least 1 task")
	}
	roles := make(map[string]config.Role)
	for name, raw := range plan.Arms {
		if !regexp.MustCompile(`^[a-z0-9]{1,12}$`).MatchString(name) {
			return nil, fmt.Errorf("compare arm %q must match [a-z0-9]{1,12}", name)
		}
		if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
			return nil, fmt.Errorf("compare arm %s requires a role list", name)
		}
		// Parse uses the same list and value validation as the run configuration.
		validated, err := config.Parse(filepath.Join(cfg.Project.Path, ".theora", "config", "theora.json"), []byte(fmt.Sprintf(`{"roles":{"implementer":%s}}`, raw)))
		if err != nil {
			return nil, fmt.Errorf("compare arm %s: %w", name, err)
		}
		if len(validated.Unknown) > 0 {
			return nil, fmt.Errorf("compare arm %s: unknown key %s", name, validated.Unknown[0])
		}
		roles[name] = validated.Roles.Implementer
	}
	return roles, nil
}

type compareIDError struct{ id string }

func (e *compareIDError) Error() string { return fmt.Sprintf("compare id %s already exists", e.id) }

type compareInputError struct{ message string }

func (e *compareInputError) Error() string { return e.message }

func compareSource(ctx context.Context, s *store.Store, source string) (graph.Task, string, error) {
	ref, err := taskReference(source)
	if err != nil {
		return graph.Task{}, "", &compareInputError{message: err.Error()}
	}
	task, err := s.Task(ctx, ref)
	if err != nil {
		return task, "", err
	}
	return compareOriginal(ctx, s, task)
}

func compareOriginal(ctx context.Context, s *store.Store, task graph.Task) (graph.Task, string, error) {
	source := task.GoalID + "/" + task.ID
	if strings.HasPrefix(task.GoalID, "theora-") || task.ID == "goal-review" || task.Compare != "" {
		return task, "", &compareInputError{message: source + ": reserved, goal-review or compare task cannot be compared"}
	}
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, nil)
	if err != nil {
		return task, "", err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		merge := runs[i]
		if merge.Stage != "merge" || merge.Status != "succeeded" {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			run := runs[j]
			if run.Attempt == merge.Attempt && run.Stage == "implement" && run.Round == 1 {
				if run.BaseCommit != "" {
					return task, run.BaseCommit, nil
				}
				break
			}
		}
		break
	}
	return task, "", &compareInputError{message: source + ": no merged attempt"}
}

func compareCard(plan comparePlan, data []byte, originals []graph.Task, bases []string, roles map[string]engine.Role) (graph.Goal, []graph.Task, []graph.Edge, error) {
	names := make([]string, 0, len(roles))
	for name := range roles {
		names = append(names, name)
	}
	slices.Sort(names)
	entries := make([]map[string]any, 0, len(originals)*len(names))
	var metas []compareTaskMeta
	for i, task := range originals {
		for j := range names {
			arm := names[(i+j)%len(names)]
			title := []rune("[" + arm + "] " + task.Title)
			title = title[:min(len(title), 200)]
			entry := map[string]any{"id": fmt.Sprintf("p%d-%s", i+1, arm), "title": string(title), "spec": task.Spec, "touches": task.Touches}
			if len(task.Allowed) > 0 {
				entry["allowed"] = task.Allowed
			}
			if task.Brief != "" {
				entry["brief"] = json.RawMessage(task.Brief)
			}
			entries = append(entries, entry)
			metas = append(metas, compareTaskMeta{Source: plan.Tasks[i], Pair: i + 1, Base: bases[i], Arm: arm, Role: roles[arm]})
		}
	}
	card, err := json.Marshal(map[string]any{"id": "theora-compare-" + plan.ID, "title": lang.Text(lang.Current(), "비교 ") + plan.ID, "spec": string(data), "tasks": entries})
	if err != nil {
		return graph.Goal{}, nil, nil, err
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(card)
	if err != nil {
		return goal, nil, nil, err
	}
	for i := range tasks {
		meta, err := json.Marshal(metas[i])
		if err != nil {
			return goal, nil, nil, err
		}
		tasks[i].Compare = string(meta)
		// Retain the original brief's bytes, not JSON encoder normalization.
		tasks[i].Brief = originals[i/len(names)].Brief
	}
	return goal, tasks, edges, nil
}

func addCompare(ctx context.Context, s *store.Store, data []byte, cfg config.Config, out io.Writer, wake string, catalog func(config.Role) (map[string]map[string]int, error), logger *slog.Logger) (int, error) {
	plan, _, err := parseComparePlan(data, cfg)
	if err != nil {
		return 2, err
	}
	return addComparePlan(ctx, s, plan, data, cfg, out, wake, catalog, logger)
}

func addComparePlan(ctx context.Context, s *store.Store, plan comparePlan, data []byte, cfg config.Config, out io.Writer, wake string, catalog func(config.Role) (map[string]map[string]int, error), logger *slog.Logger) (int, error) {
	lists, err := validateComparePlan(plan, cfg)
	if err != nil {
		return 2, err
	}
	if _, err := s.Goal(ctx, "theora-compare-"+plan.ID); err == nil {
		return 2, &compareIDError{id: plan.ID}
	} else if !errors.Is(err, store.ErrGoalNotFound) {
		return 1, err
	}
	var originals []graph.Task
	var bases []string
	for _, source := range plan.Tasks {
		task, base, err := compareSource(ctx, s, source)
		if err != nil {
			var invalid *compareInputError
			if errors.Is(err, store.ErrTaskNotFound) || errors.As(err, &invalid) {
				return 2, fmt.Errorf("compare source %s: %w", source, err)
			}
			return 1, err
		}
		originals, bases = append(originals, task), append(bases, base)
	}
	roles := make(map[string]engine.Role)
	for name, list := range lists {
		windows, err := catalog(list)
		if err != nil {
			return 1, err
		}
		roles[name], err = resolveRoleList(name, list, windows, false, logger)
		if err != nil {
			return 2, err
		}
	}
	goal, tasks, edges, err := compareCard(plan, data, originals, bases, roles)
	if err != nil {
		return 2, err
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		return 1, err
	}
	connectProjectWake(cfg.Project.Path, wake)
	goal, err = s.Goal(ctx, goal.ID)
	if err != nil {
		return 1, err
	}
	_, err = fmt.Fprintf(out, lang.Text(lang.Current(), "%s %s: %d쌍 %dTask 등록\n"), goalNumbers(cfg.Project.Path).Label(goal.Seq), goal.ID, len(originals), len(tasks))
	return resultCode(err), err
}
