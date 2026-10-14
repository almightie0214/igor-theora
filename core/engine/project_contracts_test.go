package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestEngineProjectContractSources(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	roles := t.TempDir()
	for _, role := range []string{"implementer", "reviewer", "maestro"} {
		file := filepath.Join(roles, role, "agent.md")
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(strings.Repeat("Theora role marker. ", 250)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(f.dir, ".theora", "roles", "implementer")); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(".theora", "roles", "reviewer", "agent.md"), strings.Repeat("Project reviewer marker. ", 200))
	f.write(filepath.Join(".theora", "AGENTS.md"), "Project harness marker")
	f.write("AGENTS.md", "Target must not enter instructions")
	f.deps.RoleContractsDir = roles
	f.deps.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
	if err := os.WriteFile(f.deps.HarnessContract, []byte("Theora harness must not enter"), 0600); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requireText(t, req.Instructions, "Project harness marker", "Theora role marker")
		if strings.Contains(req.Instructions, "Project reviewer marker") || strings.Contains(req.Instructions, "Theora harness must not enter") || strings.Contains(req.Instructions, "Target must not enter") {
			t.Error("wrong implementer instructions", req.Instructions)
		}
		if n == 0 {
			return writeSubmit("t1.txt", "implemented\n"), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "done", "tests_run": []string{}})), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Instructions, "Project harness marker", "Project reviewer marker")
		if strings.Contains(req.Instructions, "Theora role marker") {
			t.Error("Theora reviewer entered", req.Instructions)
		}
		return passReview(), nil
	})
	f.done()
	if f.task("t1").Status != graph.Done || f.provider.count("t1/implementer") == 0 || f.provider.count("t1/reviewer") == 0 {
		t.Fatal("project contract run did not complete", f.log.String())
	}
}
