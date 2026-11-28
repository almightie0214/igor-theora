package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestCandidateAssets(t *testing.T) { synctest.Test(t, bubbleTestCandidateAssets) }

func bubbleTestCandidateAssets(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f := newFixture(t, []graph.Task{{ID: "T-1"}, {ID: "T-2"}}, nil)
	a := laneAttempt(t, f)
	parent := a.runID
	var mu sync.Mutex
	steps := [3]int{}
	f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		index := laneRequestIndex(req)
		mu.Lock()
		step := steps[index]
		steps[index]++
		mu.Unlock()
		if step == 0 {
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "draft", "description": "draft skill", "body": fmt.Sprintf("owner-%d", index)})), nil
		}
		if index != 0 {
			return response(toolCall("submit", map[string]any{"summary": "lane complete", "tests_run": []string{}})), nil
		}
		if step == 1 {
			return response(toolCall("delegate", map[string]any{"lanes": laneInputs()})), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "parent complete", "tests_run": []string{}})), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	rows := laneRows(t, f, parent)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	checkCandidateOwners(t, f, []int64{parent, rows[0].ID, rows[1].ID})
	checkCandidateContinuation(t, f, a, parent)
	if entries, err := os.ReadDir(filepath.Join(home, ".theora")); err == nil && len(entries) != 0 {
		t.Fatalf("saved to home: %v", entries)
	} else if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func checkCandidateOwners(t *testing.T, f *fixture, owners []int64) {
	for index, id := range owners {
		root := filepath.Join(f.dir, ".theora", "agent-assets", "G-1", "T-1", "a1", fmt.Sprint(id))
		events, err := f.db.Events(f.ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, event := range events {
			if event.Kind == "note" && strings.Contains(event.Payload, "draft") && strings.Contains(event.Payload, "digest") {
				found = true
			}
		}
		if !found {
			t.Fatalf("owner %d has no candidate note: %+v", id, events)
		}
		checkAssetOwner(t, root, fmt.Sprintf("owner-%d", index))
	}
}

func checkCandidateContinuation(t *testing.T, f *fixture, a *attemptState, parent int64) {
	continued, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 2, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	a.runID = continued
	var next agent.Spec
	f.e.bindAssets(f.ctx, &next, a, 0)
	if filepath.Base(next.AssetRoot) != fmt.Sprint(parent) {
		t.Fatalf("continued parent root %s", next.AssetRoot)
	}
	other := *a
	other.task.ID = "T-2"
	other.runID = continued + 1
	var separate agent.Spec
	f.e.bindAssets(f.ctx, &separate, &other, 0)
	if separate.AssetRoot == next.AssetRoot || strings.Contains(separate.AssetRoot, filepath.Join("G-1", "T-1")) {
		t.Fatalf("other task root %s", separate.AssetRoot)
	}
	other.task.ID, other.task.Attempt = "T-1", 2
	f.e.bindAssets(f.ctx, &separate, &other, 0)
	if separate.AssetRoot == next.AssetRoot || !strings.Contains(separate.AssetRoot, filepath.Join("T-1", "a2")) {
		t.Fatalf("other attempt root %s", separate.AssetRoot)
	}
}

func checkAssetOwner(t *testing.T, root, body string) {
	found := false
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), body) {
			found = true
		}
		for _, other := range []string{"owner-0", "owner-1", "owner-2"} {
			if other != body && strings.Contains(string(data), other) {
				t.Errorf("owner root %s contains %s", root, other)
			}
		}
		return nil
	})
	if err != nil || !found {
		t.Fatalf("owner %s body %q: found=%v err=%v", root, body, found, err)
	}
}
