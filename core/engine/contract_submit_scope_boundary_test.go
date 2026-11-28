package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

type scopeSnapshotGit struct {
	Git
	armed *atomic.Bool
	files chan []string
}

func (g scopeSnapshotGit) SubmitTree(ctx context.Context, path, base string) (string, []string, error) {
	tree, files, err := g.Git.SubmitTree(ctx, path, base)
	if err == nil && g.armed.Load() {
		g.files <- slices.Clone(files)
	}
	return tree, files, err
}

func checkScopeSubmission(t *testing.T, tc submitScopeCase) {
	allowed := []string{"src/main.go"}
	if tc.noAllowed {
		allowed = nil
	}
	f := newFixture(t, []graph.Task{{ID: "T-1", Allowed: allowed}}, nil)
	if tc.name == "missing grounds and spec claim" {
		scopeSQL(t, f, "UPDATE tasks SET spec=? WHERE goal_id='G-1' AND id='T-1'", "Implement T-1. Explicit exception: src/setup_test.go fixture may also change.")
	}
	f.setGate([]string{"fixture", "content", tc.file, "changed\n"})
	if len(tc.check) > 0 {
		f.base = f.commit(map[string]string{tc.file: "old\n"})
		f.moveMain(f.base)
	}
	snapshots := make(chan []string, 4)
	armed := new(atomic.Bool)
	f.e.deps.Git = scopeSnapshotGit{Git: f.git, armed: armed, files: snapshots}
	var adjacent []agent.Adjacent
	if tc.rule != "" {
		adjacent = []agent.Adjacent{{File: tc.file, Rule: tc.rule, Reason: "file-specific grounds", Check: tc.check}}
	}
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		armed.Store(true)
		if n != 0 {
			t.Errorf("submit was not accepted on the first response: %d", n)
		}
		return allowedWrites([]string{tc.file}, adjacent), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet := req.Items[0].Text
		base, candidate, ok := strings.Cut(packetValue(packet, "Diff: "), "..")
		if !ok {
			t.Fatal("review packet lacks actual candidate diff")
		}
		files, err := f.git.ChangedFiles(f.ctx, base, candidate)
		if err != nil || !slices.Equal(files, []string{tc.file}) {
			t.Fatalf("review candidate files = %v, want %s: %v", files, tc.file, err)
		}
		if tc.match != "" {
			requireText(t, packet, "# Changes outside allowed paths", tc.file+" "+tc.match)
		}
		if tc.name == "missing grounds and spec claim" {
			requireText(t, packet, "Explicit exception: src/setup_test.go fixture may also change.")
		}
		return passReview(), nil
	})
	f.until(func() bool { status := f.task("T-1").Status; return status == graph.Done || status == graph.Blocked })
	if f.task("T-1").Status != graph.Done {
		t.Fatalf("scope flow blocked: %+v", f.runs("T-1"))
	}
	if f.provider.count("T-1/implementer") != 1 || f.provider.count("T-1/reviewer") != 1 {
		t.Fatal("submission did not reach review")
	}
	if len(snapshots) != 1 || !slices.Equal(awaitSignal(t, f.waitCtx, snapshots), []string{tc.file}) {
		t.Fatal("submit snapshot did not contain actual change")
	}
	checkScopeRecords(t, f, tc.file, adjacent)
	if len(tc.check) > 0 {
		// The declared 2a regression pair runs in the review stage before its reviewer.
		reviews := runsAt(f.runs("T-1"), "review")
		if len(reviews) != 1 {
			t.Fatal("candidate checks did not run in the review stage", reviews)
		}
		requireText(t, reviews[0].Result, `"label":"[base]"`, `"label":"[candidate]"`)
		if strings.Contains(runsAt(f.runs("T-1"), "gate")[0].Result, `"label":"[base]"`) {
			t.Fatal("candidate checks leaked into the gate")
		}
	}
}

func checkScopeRecords(t *testing.T, f *fixture, file string, adjacent []agent.Adjacent) {
	gates := runsAt(f.runs("T-1"), "gate")
	if len(gates) != 1 || gates[0].Status != "succeeded" {
		t.Fatalf("gate did not test the candidate: %+v", gates)
	}
	files, err := f.git.ChangedFiles(f.ctx, f.base, f.task("T-1").MergedCommit)
	if err != nil || !slices.Equal(files, []string{file}) {
		t.Fatalf("merged files = %v, want %s: %v", files, file, err)
	}
	implement := runsAt(f.runs("T-1"), "implement")
	var submit agent.Submit
	if len(implement) != 1 || json.Unmarshal([]byte(implement[0].Result), &submit) != nil || !slices.EqualFunc(submit.Adjacent, adjacent, func(a, b agent.Adjacent) bool {
		return a.File == b.File && a.Rule == b.Rule && a.Reason == b.Reason && slices.Equal(a.Check, b.Check)
	}) {
		t.Fatalf("stored submit lost grounds: %+v", implement)
	}
	events, err := f.db.Events(f.ctx, implement[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		var note struct {
			Files []string `json:"submit_files"`
		}
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && slices.Equal(note.Files, []string{file}) {
			found = true
		}
	}
	if !found {
		t.Fatal("actual submit files were not recorded")
	}
}
