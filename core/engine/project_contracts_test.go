package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestEngineContractSourcesApplyNextRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, []graph.Edge{{From: "t1", To: "t2"}})
	roles := filepath.Join(t.TempDir(), "roles")
	if err := os.Rename(filepath.Join(f.dir, ".theora", "roles"), roles); err != nil {
		t.Fatal(err)
	}
	f.deps.RoleContractsDir = roles
	f.deps.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
	if err := os.WriteFile(f.deps.HarnessContract, []byte("Theora harness marker"), 0600); err != nil {
		t.Fatal(err)
	}
	f.write("AGENTS.md", "Target instructions must not enter")
	f.e = New(f.deps)
	var requests []codex.Request
	for _, id := range []string{"t1", "t2"} {
		f.provider.set(id+"/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			requests = append(requests, req)
			want, absent := []string{"Theora harness marker", "Follow the task contract."}, []string{"Project harness marker", "Project reviewer marker"}
			if id == "t2" {
				want, absent = absent, want
			}
			requireText(t, req.Instructions, want...)
			for _, marker := range append(absent, "Target instructions must not enter") {
				if strings.Contains(req.Instructions, marker) {
					t.Error("wrong contract instructions", req.Instructions)
				}
			}
			if id == "t1" {
				// Add contracts after the first run has consumed its instructions.
				f.write(filepath.Join(".theora", "AGENTS.md"), "Project harness marker")
				f.write(filepath.Join(".theora", "roles", "reviewer", "agent.md"), strings.Repeat("Project reviewer marker. ", 200))
			}
			return passReview(), nil
		})
	}
	f.done()
	if len(requests) != 2 || requests[0].RunID == requests[1].RunID {
		t.Fatal("expected two distinct review runs", requests)
	}
	for i, id := range []string{"t1", "t2"} {
		runs := runsAt(f.runs(id), "review")
		if f.task(id).Status != graph.Done || len(runs) != 1 || runs[0].Status != "succeeded" || strconv.FormatInt(runs[0].ID, 10) != requests[i].RunID {
			t.Fatal("review did not complete", runs, f.task(id))
		}
		source := "theora"
		if i == 1 {
			source = "project"
		}
		assertReviewContractLog(t, f.log.String(), requests[i].RunID, "g1/"+id, source)
	}
}

func assertReviewContractLog(t *testing.T, logs, runID, task, source string) {
	found := 0
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		var record struct {
			Msg, Level, Stage, Harness, Reviewer, Task string

			Run int64
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err, line)
		}
		if record.Msg == "contracts" && strconv.FormatInt(record.Run, 10) == runID {
			found++
			if record.Level != "INFO" || record.Stage != "review" || record.Task != task || record.Harness != source || record.Reviewer != source {
				t.Fatal("incorrect sources for consumed run", line)
			}
		}
	}
	if found != 1 {
		t.Fatalf("run %s: contracts INFO count=%d; logs=%s", runID, found, logs)
	}
}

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
		if err := os.WriteFile(filepath.Join(roles, role, "tools.md"), []byte(role+" tool instructions."), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(roles, "tools.md"), []byte("Shared tool instructions."), 0600); err != nil {
		t.Fatal(err)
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
