package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestBudgetSubmitWithGitLineEndings(t *testing.T) {
	t.Parallel()
	for _, edited := range []bool{false, true} {
		t.Run(map[bool]string{false: "unchanged", true: "edited"}[edited], func(t *testing.T) {
			t.Parallel()
			f := newGitFixture(t, oneTask(), nil)
			f.e.deps.ReadLineBudget = func(data []byte) (LineBudget, error) {
				var b LineBudget
				err := json.Unmarshal(data, &b)
				return b, err
			}
			f.gitCmd("config", "core.autocrlf", "false")
			cap, err := json.MarshalIndent(LineBudget{100, 100, 100, 12, 5, nil}, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			f.base = f.commit(map[string]string{"theora.budget.json": string(cap) + "\n"})
			f.moveMain(f.base)
			f.gitCmd("config", "core.autocrlf", "true")
			_, a := seedTaskImplementRun(t, f, "t1")
			path := filepath.Join(a.worktree, "theora.budget.json")
			checkout, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(checkout), "\r\n") || strings.Contains(f.fileAt(a.base, "theora.budget.json"), "\r\n") {
				t.Fatalf("fixture did not convert LF blob to CRLF checkout: %q %v", checkout, err)
			}
			if diff, err := f.git.Local(f.ctx, a.worktree, "diff", "--name-only", "-z", a.base, "--", "theora.budget.json"); err != nil || diff != "" {
				t.Fatal("Git considers untouched checkout dirty", diff, err)
			}
			if edited {
				if err := os.WriteFile(path, []byte(strings.Replace(string(checkout), "100", "101", 1)), 0600); err != nil {
					t.Fatal(err)
				}
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return response(toolCall("submit", map[string]any{"summary": "submit", "tests_run": []string{}})), nil
				}
				if !edited {
					t.Error("unchanged CRLF checkout was rejected")
				}
				requireText(t, itemsText(req.Items), "theora.budget.json is outside Task scope")
				return response(toolCall("ask_user", map[string]any{"question": "scope rejected"})), nil
			})
			result, err := f.e.agent(f.ctx, a, "implementer")
			if (!edited && (err != nil || result.Kind != "submit")) || (edited && failure(err) != graph.NeedsInput) {
				t.Fatalf("edited=%v: %+v %v", edited, result, err)
			}
		})
	}
}
