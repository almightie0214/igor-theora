package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type tellScript func(context.Context, codex.Request) (codex.Response, error)

func (s tellScript) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	return s(ctx, req)
}

func seedTellTask(t *testing.T, s *store.Store) graph.TaskRef {
	ref := seedTask(t, s)
	if err := s.SetGoalIssue(context.Background(), ref.GoalID, 9); err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestE2EMaestroRepliesToTell(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	remote := t.TempDir()
	gitTest(t, remote, "init", "--bare")
	gitTest(t, dir, "remote", "add", "fixture", remote)
	gitTest(t, dir, "push", "-u", "fixture", "main")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ref := seedTellTask(t, s)
	repo, err := gitops.Open(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	provider := tellScript(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		if req.Model != "maestro" {
			close(started)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		if !strings.Contains(req.Items[0].Text, "Reason for this run:") || !strings.Contains(req.Items[0].Text, "Please explain") {
			t.Errorf("missing tell trigger: %s", req.Items[0].Text)
		}
		return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", CallID: "reply", Name: "reply", Arguments: `{"text":"Explanation\nMore detail"}`}}}, nil
	})
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	limits := engineLimits(cfg)
	limits.TickInterval = 5 * time.Millisecond
	role := engine.Role{Provider: "codex", Model: "maestro", ContextTokens: 166667}
	e := engine.New(engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: clock{}, Limits: limits,
		Roles:       engine.Roles{Implementer: engine.Role{Provider: "codex", Model: "implementer", ContextTokens: 166667}, Reviewer: role, Maestro: role},
		ProjectPath: dir, Branch: "main", RoleContractsDir: cfg.Project.RoleContracts, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("attempt did not start")
	}
	for round := 1; round <= 7; round++ {
		code, _, stderr := invoke(t, dir, "task", "tell", "g/t", "Please explain")
		if code != 0 {
			t.Fatalf("tell: %d %s", code, stderr)
		}
		code, log, stderr := invoke(t, dir, "log", "g/t")
		if code != 0 || !strings.Contains(log, `"operator_message":{"by":"human","text":"Please explain"}`) {
			t.Fatalf("log: %d %s %s", code, log, stderr)
		}
		waitTellReply(t, ctx, s, ref, round)
	}
	code, status, stderr := invoke(t, dir, "status")
	if code != 0 || !strings.Contains(status, "g/t  reply: Explanation\n") || strings.Contains(status, "More detail") {
		t.Fatalf("status: %d %s %s", code, status, stderr)
	}
	server := httptest.NewServer(uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)))
	defer server.Close()
	checkUIResponse(t, server, "GET", "/status", 200, "g/t  reply: Explanation")
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.Running {
		t.Fatalf("tell interrupted task: %+v %v", task, err)
	}
}

func waitTellReply(t *testing.T, ctx context.Context, s *store.Store, ref graph.TaskRef, round int) {
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		run, err := s.LastSucceededMaestroRun(ctx, ref)
		if err == nil && run.Round == round {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no reply: %v", err)
		case <-tick.C:
		}
	}
}

func TestStatusMaestroSection(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	ctx := context.Background()
	old := seedRun(t, s, "implement", 1)
	_, status, _ := invoke(t, dir, "status")
	if strings.Contains(status, "MAESTRO") {
		t.Fatalf("empty section: %s", status)
	}
	id := seedRun(t, s, "maestro", 1)
	if err := s.AppendEvent(ctx, id, "tool_call", `{}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","reason":"Do this\nDetails"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, old, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	code, status, stderr := invoke(t, dir, "status", "g")
	if code != 0 || !strings.HasSuffix(status, "\nMAESTRO\ng/t  escalate: Do this\ng/t  limit reached\n") {
		t.Fatalf("section: %d %s %s", code, status, stderr)
	}
	id = seedRun(t, s, "maestro", 1)
	if err := s.AppendEvent(ctx, id, "tool_call", `{}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"answer","text":"Use text"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	_, status, _ = invoke(t, dir, "status")
	if strings.Contains(status, "MAESTRO") {
		t.Fatalf("stale section: %s", status)
	}
}

func TestTellCLIAndUI(t *testing.T) {
	t.Parallel()
	for _, tc := range []uiPostCase{
		{"tell", "running", "g/t", "hello", 200},
		{"tell", "blocked", "g/t", "hello", 200},
		{"tell", "ready", "g/missing", "hello", 409},
		{"tell", "running", "g/t", " \t", 400},
		{"tell", "running", "bad", "hello", 400},
	} {
		t.Run(tc.state+tc.target+tc.text, func(t *testing.T) { checkUIPostMatchesCLI(t, tc) })
	}
	dir, s := projectStore(t)
	seedTask(t, s)
	code, _, _ := invoke(t, dir, "task", "tell", "g/t", "hello")
	if code != 1 {
		t.Fatalf("unstarted tell exit = %d", code)
	}
	for _, tc := range []struct {
		method, origin, media, body string
		code                        int
	}{
		{"POST", "http://localhost:7470", "application/x-www-form-urlencoded", "task=g%2Ft&text=hi", 409},
		{"POST", "http://evil.example", "application/x-www-form-urlencoded", "task=g%2Ft&text=hi", 403},
		{"GET", "", "", "", 405},
		{"POST", "", "application/json", `{}`, 400},
		{"POST", "", "application/x-www-form-urlencoded", "task=g%2Ft&text=hi&text=again", 400},
		{"POST", "", "application/x-www-form-urlencoded", "task=g%2Ft&text=hi&extra=x", 400},
		{"POST", "", "application/x-www-form-urlencoded", "task=g%2Ft", 400},
	} {
		req := httptest.NewRequest(tc.method, "http://127.0.0.1:7470/task/tell", strings.NewReader(tc.body))
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		req.Header.Set("Content-Type", tc.media)
		resp := httptest.NewRecorder()
		uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
		if resp.Code != tc.code {
			t.Fatalf("tell HTTP %+v: %d %s", tc, resp.Code, resp.Body.String())
		}
	}
}
