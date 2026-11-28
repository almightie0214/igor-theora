package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestGoalCloseWebCache(t *testing.T) {
	for _, entry := range []struct {
		name  string
		close func(*testing.T, string, *store.Store, bool)
	}{
		{"CLI", closeWebCacheCLI},
		{"console", closeWebCacheConsole},
	} {
		for _, state := range []string{"cached", "absent", "refused"} {
			t.Run(entry.name+"/"+state, func(t *testing.T) {
				testHome(t)
				project, s := projectStore(t)
				ref := seedTask(t, s)
				web := filepath.Join(project, ".theora", "web")
				if state == "cached" || state == "refused" {
					writeTestFile(t, filepath.Join(web, "G-1", "T-1", "page.json"), "task page")
					writeTestFile(t, filepath.Join(web, "G-2", "T-1", "page.json"), "other page")
				}
				if state == "refused" {
					transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
				}
				entry.close(t, project, s, state == "refused")
				checkClosedWebCacheFiles(t, web, state)
				task, err := s.Task(t.Context(), ref)
				designOK(t, err)
				want := graph.Blocked
				if state == "refused" {
					want = graph.Running
				}
				if task.Status != want {
					t.Fatalf("task status = %s, want %s", task.Status, want)
				}
			})
		}
	}
}

func closeWebCacheCLI(t *testing.T, project string, _ *store.Store, refused bool) {
	t.Helper()
	code, out, stderr := invoke(t, t.TempDir(), "--project", project, "goal", "close", "G-1", "withdrawn")
	if refused {
		if code != 1 || out != "" || !strings.Contains(stderr, "running task") {
			t.Fatalf("close refused: %d %q %q", code, out, stderr)
		}
	} else if code != 0 || out != "Closed 1 tasks\n" || stderr != "" {
		t.Fatalf("close: %d %q %q", code, out, stderr)
	}
}

func closeWebCacheConsole(t *testing.T, project string, s *store.Store, refused bool) {
	t.Helper()
	ctx := contractContext(t)
	c := newConsoleControl(ctx, project, "", newConsoleSignals(ctx))
	c.wakeEngine = func(string, string) {}
	target := consoleTarget{Path: project, Store: s, Home: project}
	out := runDeclaredWrite(t, c, target, "/goal/close", "application/x-www-form-urlencoded", "goal=G-1&reason=withdrawn")
	if refused {
		if out.Code != 409 || !strings.Contains(out.Body.String(), "running task") {
			t.Fatalf("close refused: %d %s", out.Code, out.Body)
		}
	} else if out.Code != 200 || out.Body.String() != "closed 1 tasks" {
		t.Fatalf("close: %d %s", out.Code, out.Body)
	}
}

func checkClosedWebCacheFiles(t *testing.T, web, state string) {
	t.Helper()
	switch state {
	case "cached", "absent":
		if _, err := os.Stat(filepath.Join(web, "G-1")); !os.IsNotExist(err) {
			t.Fatalf("closed Goal cache still exists: %v", err)
		}
	case "refused":
		if got := readFileString(t, filepath.Join(web, "G-1", "T-1", "page.json")); got != "task page" {
			t.Fatalf("refused close changed cache: %q", got)
		}
	}
	if state == "cached" || state == "refused" {
		if got := readFileString(t, filepath.Join(web, "G-2", "T-1", "page.json")); got != "other page" {
			t.Fatalf("another Goal cache changed: %q", got)
		}
	}
}
