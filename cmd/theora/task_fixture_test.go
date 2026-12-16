package main_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func taskRunner(t *testing.T, home, profile, id string, answer testdir.Answer) func(context.Context) error {
	t.Helper()
	return taskRunnerWithClient(t, home, profile, id, testdir.Model(t, answer))
}

func taskRunnerWithClient(t *testing.T, home, profile, id string, client *http.Client) func(context.Context) error {
	t.Helper()
	opts := taskOptions(t, home, profile, client)
	return func(ctx context.Context) error {
		if err := taskloop.Run(ctx, id, opts); err != nil {
			return fmt.Errorf("%w\n%s", err, opts.Progress)
		}
		return nil
	}
}

func taskOptions(t *testing.T, home, profile string, client *http.Client) taskloop.Options {
	t.Helper()
	db, err := store.OpenExisting(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	var log bytes.Buffer
	return taskloop.Options{Home: home, Profile: profile, Store: db, Client: client, WorkerExe: binaryPath("theora-worker"), Progress: &log,
		StartWorker: testdir.HostWorker}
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
