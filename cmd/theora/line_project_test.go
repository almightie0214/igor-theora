package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRunLineBudgetProjectBoundary(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"other", "untracked-marker", "theora", "missing-budget", "invalid-budget"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := gitProject(t)
			applies := mode != "other" && mode != "untracked-marker"
			if mode != "other" {
				writeTestFile(t, filepath.Join(dir, "docs", "core", "REVIEW-PROTOCOL.md"), "Theora review protocol\n")
				if applies {
					gitTest(t, dir, "add", "docs/core/REVIEW-PROTOCOL.md")
				}
			}
			if mode == "theora" || mode == "invalid-budget" {
				budget := `{"core_lines":100,"core_package_lines":100,"cmd_theora_lines":100,"core_packages":12,"sqlite_tables":13}`
				if mode == "invalid-budget" {
					budget = "invalid budget"
				}
				writeTestFile(t, filepath.Join(dir, "theora.budget.json"), budget)
				gitTest(t, dir, "add", "theora.budget.json")
			}
			if applies {
				gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Theora policy")
				// Startup must use the branch tree even if the checkout marker is gone.
				if err := os.Remove(filepath.Join(dir, "docs", "core", "REVIEW-PROTOCOL.md")); err != nil {
					t.Fatal(err)
				}
			}
			remote := t.TempDir()
			gitTest(t, remote, "init", "--bare")
			gitTest(t, dir, "remote", "add", "fixture", remote)
			gitTest(t, dir, "push", "-u", "fixture", "main")
			runLineBudgetProject(t, dir, mode, applies)
		})
	}
}

func runLineBudgetProject(t *testing.T, dir, mode string, applies bool) {
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer.Model = "implementer"
	cfg.Roles.Implementer.ContextTokens = 166667
	cfg.Limits.MaxAttempts = 1
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "codex-auth.json"), `{"access_token":"test","refresh_token":"test","account_id":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	deps, closeDeps, err := localRunDeps(t, ctx, cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDeps()
	if (deps.MeasureLines != nil) != applies || (deps.ReadLineBudget != nil) != applies {
		t.Fatalf("wrong budget wiring: applies=%v", applies)
	}
	ref := seedTellTask(t, deps.Store)
	var packet string
	deps.Provider = tellScript(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		if req.Model != "implementer" {
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		packet = req.Items[0].Text
		return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", CallID: "ask", Name: "ask_user", Arguments: `{"question":"prepare reached implementer"}`}}}, nil
	})
	deps.Reload = nil // Keep this test's role model and attempt limit.
	deps.Limits.TickInterval = 5 * time.Millisecond
	deps.Revision = func() string { return "" }
	deps.AfterTick = func() {
		task, err := deps.Store.Task(ctx, ref)
		if err == nil && task.Status == graph.Blocked {
			cancel()
		}
	}
	runErr := engine.New(deps).Run(ctx)
	checkLineProjectOutcome(t, deps, ref, runErr, packet, mode, applies)
}

func checkLineProjectOutcome(t *testing.T, deps engine.Deps, ref graph.TaskRef, runErr error, packet, mode string, applies bool) {
	runs, err := deps.Store.Runs(context.Background(), ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(runErr, context.Canceled) {
		t.Fatalf("engine did not reach terminal task outcome: %v; runs=%+v; packet=%s", runErr, runs, packet)
	}
	wantStatus := "succeeded"
	if mode == "missing-budget" || mode == "invalid-budget" {
		wantStatus = "failed"
		if packet != "" {
			t.Fatal("broken Theora budget reached implementer")
		}
	} else if !strings.Contains(packet, "ID: t") || strings.Contains(packet, "# Code size budget") != applies {
		t.Fatalf("wrong implementer packet: %s", packet)
	}
	for _, run := range runs {
		if run.Stage == "prepare" {
			if run.Status != wantStatus || wantStatus == "failed" && run.Failure != graph.InternalError {
				t.Fatalf("prepare did not keep budget outcome: %+v", run)
			}
			return
		}
	}
	t.Fatal("prepare run missing", runs)
}
