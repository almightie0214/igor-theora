package main_test

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func taskRunner(t *testing.T, home, profile, id string, answer testdir.Answer) func(context.Context) error {
	t.Helper()
	return taskRunnerWithServer(t, home, profile, id, testdir.TaskModel(t, answer))
}

func taskRunnerWithServer(t *testing.T, home, profile, id, server string) func(context.Context) error {
	t.Helper()
	opts := taskOptions(home, profile)
	return func(ctx context.Context) error {
		if err := testdir.RunTask(ctx, id, server, opts); err != nil {
			return fmt.Errorf("%w\n%s", err, opts.Progress)
		}
		return nil
	}
}

func taskOptions(home, profile string) taskloop.Options {
	return taskloop.Options{Home: home, Profile: profile, WorkerExe: binaryPath("theora-worker"), Progress: new(bytes.Buffer), StartWorker: testdir.HostWorker}
}

func (p taskProject) run(ctx context.Context, id string, answer testdir.Answer) error {
	p.t.Helper()
	return taskRunner(p.t, p.home, p.profile, id, answer)(ctx)
}

func registerTask(t *testing.T, home, profile, repo, outcome, criterion string) string {
	t.Helper()
	path := filepath.Join(testdir.New(t), "task.json")
	spec := taskloop.Task{Repo: repo, Base: "main", Title: "Edition note", Outcome: outcome, Criteria: []gate.Criterion{{Text: criterion, Verify: "review"}}}
	testdir.WriteJSON(t, path, spec)
	return addTaskCLI(t, home, profile, path)
}
