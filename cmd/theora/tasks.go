package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func databaseCommand(ctx context.Context, a arguments, project, cwd string, out io.Writer) (code int, err error) {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if err != nil && code == 0 {
			code = 1
		}
	}()
	switch a.command {
	case "goal add", "goal update":
		path := a.values[0]
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		if a.command == "goal update" {
			return updateGoal(ctx, s, path, out)
		}
		return addGoal(ctx, s, path)
	case "goal close":
		if strings.TrimSpace(a.values[0]) == "" || strings.TrimSpace(a.values[1]) == "" {
			return 2, errors.New("goal and close reason must not be blank")
		}
		count, err := s.CloseGoal(ctx, a.values[0], a.values[1])
		if err != nil {
			return 1, err
		}
		_, err = fmt.Fprintf(out, "Closed %d tasks\n", count)
		return resultCode(err), err
	case "task retry", "task answer":
		return taskCommand(ctx, s, a, project)
	case "status":
		err = statusOutput(ctx, s, a.values, out)
	case "log":
		return logOutput(ctx, s, a, out)
	}
	return resultCode(err), err
}

func addGoal(ctx context.Context, s *store.Store, path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 1, fmt.Errorf("read goal: %w", err)
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	if err != nil {
		return 2, err
	}
	err = s.AddGoal(ctx, goal, tasks, edges)
	return resultCode(err), err
}

func updateGoal(ctx context.Context, s *store.Store, path string, out io.Writer) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 1, fmt.Errorf("read goal: %w", err)
	}
	count, err := s.UpdateGoal(ctx, data)
	if err != nil {
		var invalid *graph.SpecError
		if errors.As(err, &invalid) {
			return 2, err
		}
		return 1, err
	}
	_, err = fmt.Fprintf(out, "Updated %d items\n", count)
	return resultCode(err), err
}

func taskReference(text string) (graph.TaskRef, error) {
	parts := strings.Split(text, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return graph.TaskRef{}, errors.New("expected <goal>/<task>")
	}
	return graph.TaskRef{GoalID: parts[0], ID: parts[1]}, nil
}

func taskCommand(ctx context.Context, s *store.Store, a arguments, project string) (code int, err error) {
	ref, err := taskReference(a.values[0])
	if err != nil {
		return 2, err
	}
	// Keep the answer note and transition together across operator processes.
	path := filepath.Join(project, ".theora", "data", "task.lock")
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return 1, fmt.Errorf("acquire task lock (another task command may be running): %w", err)
	}
	defer func() {
		err = errors.Join(err, os.Remove(path))
		if err != nil && code == 0 {
			code = 1
		}
	}()
	if err := lock.Close(); err != nil {
		return 1, err
	}
	task, err := s.Task(ctx, ref)
	if err != nil {
		return 1, err
	}
	event := graph.Event{Kind: graph.Retry}
	if a.command == "task answer" {
		event.Kind = graph.Answer
	} else if event.AllDependenciesDone, err = s.DependenciesDone(ctx, ref); err != nil {
		return 1, err
	}
	tr, err := graph.Next(task, event)
	if err != nil {
		return 1, err
	}
	if event.Kind == graph.Answer {
		if strings.TrimSpace(a.values[1]) == "" {
			return 2, errors.New("answer must not be empty")
		}
		if err := appendAnswer(ctx, s, ref, task.BlockedReason, a.values[1]); err != nil {
			return 1, err
		}
	}
	err = s.ApplyTransition(ctx, ref, tr, time.Now())
	return resultCode(err), err
}

func appendAnswer(ctx context.Context, s *store.Store, ref graph.TaskRef, reason, answer string) error {
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil {
		return err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "implement" || run.Failure != graph.NeedsInput {
			continue
		}
		payload, err := json.Marshal(map[string]any{"operator_answer": struct{ Question, Answer string }{strings.TrimPrefix(reason, "needs_input: "), answer}})
		if err != nil {
			return err
		}
		return s.AppendEvent(ctx, run.ID, "note", string(payload), time.Now())
	}
	return errors.New("needs_input task has no matching implement run")
}
