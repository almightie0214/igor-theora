package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkGoalFixAssets(t *testing.T) {
	for _, own := range []bool{false, true} {
		t.Run(fmt.Sprint(own), fixtureBubble(func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", os.Getenv("HOME"))
			checkGoalAssetFix(t, own)
		}))
	}
}

func goalAssetFixture(t *testing.T) (*fixture, string) {
	f := newFixture(t, twoReviewTasks(), nil)
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	selectExecution(t, f, "task", "start", "g1/t2")
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "original", "description": "original", "body": "original fixed source"}), toolCall("record_decision", map[string]any{"situation": "original decision", "choice": "original choice", "reason": "original reason"})), nil
		}
		return writeSubmit("t1.txt", "original task\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Done && f.task("t2").Status == graph.Done })
	var original string
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			text := requestText(req)
			requireText(t, text, "original decision", "original choice")
			original = goalAssetPath(t, text, "# Asset manifest: t1\n\n")
			return response(toolCall("read_file", map[string]any{"path": original})), nil
		}
		requireAssetOutput(t, req, "original fixed source")
		return rejectReview(), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool { return f.e.goalReview != nil })
	f.waitJobs()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 1 || runs[0].Status != "succeeded" || original == "" {
		t.Fatalf("initial Goal review: %+v; %s", runs, f.log.String())
	}
	return f, original
}

func checkGoalAssetFix(t *testing.T, own bool) {
	f, original := goalAssetFixture(t)
	f.provider.set("goal-review/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			items := []codex.Item{toolCall("record_decision", map[string]any{"situation": "fix decision", "choice": "fix choice", "reason": "fix reason"})}
			if own {
				items = append(items, toolCall("save_skill", map[string]any{"role": "implementer", "name": "fix-only", "description": "fix", "body": "new fix source"}))
			}
			return response(items...), nil
		}
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "fixed interaction\n"}), toolCall("submit", map[string]any{"summary": "Goal fix", "tests_run": []string{}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "compare original source"}}})), nil
	})
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("goal-review"), nil)
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	step := 0
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		step++
		if step == 1 {
			return goalAssetReads(t, req, original, own), nil
		}
		requireGoalAssetOutputs(t, req, own)
		cancel()
		return codex.Response{}, ctx.Err()
	})
	a.entry = "capture"
	err := f.e.roundStages(ctx, a)
	if err == nil || step != 2 {
		t.Fatalf("fix review did not read then interrupt: %v step=%d", err, step)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	checkGoalAssetRestart(t, f, original, own)
}

func checkGoalAssetRestart(t *testing.T, f *fixture, original string, own bool) {
	f.e = New(f.e.deps)
	a, err := f.e.resume(f.ctx, f.task("goal-review"))
	if err != nil || a == nil || a.entry != "capture" {
		t.Fatalf("fix review restart entry missing: %+v %v", a, err)
	}
	step := 0
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		step++
		if step == 1 {
			return goalAssetReads(t, req, original, own), nil
		}
		requireGoalAssetOutputs(t, req, own)
		return passReview(1), nil
	})
	// The restart job settles the worktree before its first stage.
	if _, err := f.e.resumeTree(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if step != 2 {
		t.Fatal("restarted review did not read fixed evidence", step)
	}
	if err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.applyCompleted(f.ctx, a.task, outcome{event: graph.Event{Kind: graph.AttemptMerged, Commit: a.merged}}); err != nil {
		t.Fatal(err)
	}
	if err := f.e.publishAssets(f.ctx); err != nil {
		t.Fatal(err)
	}
	if task := f.task("goal-review"); task.Status != graph.Done {
		t.Fatal(task)
	}
	checkGoalAssetPublication(t, f, own)
}

func checkGoalAssetPublication(t *testing.T, f *fixture, own bool) {
	requests := 0
	for _, run := range f.runs("goal-review") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			var note struct {
				Request *assetRequest `json:"asset_request"`
			}
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Request != nil {
				requests++
				var assets []reviewAsset
				if json.Unmarshal([]byte(note.Request.Manifest), &assets) != nil || len(assets) != 1 || assets[0].Name != "fix-only" {
					t.Fatalf("historical candidates became publication targets: %s", note.Request.Manifest)
				}
			}
		}
	}
	want := 0
	if own {
		want = 1
		data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".theora", "skills", "implementer", "fix-only.md"))
		if err != nil || !strings.Contains(string(data), "new fix source") {
			t.Fatalf("fix publication: %q %v", data, err)
		}
	}
	if requests != want {
		t.Fatalf("publication requests = %d, want %d", requests, want)
	}
}

func goalAssetPath(t *testing.T, text, heading string) string {
	_, section, ok := strings.Cut(text, heading)
	var assets []reviewAsset
	if !ok || json.NewDecoder(strings.NewReader(section)).Decode(&assets) != nil || len(assets) != 1 || len(assets[0].Files) != 1 {
		t.Fatalf("manifest unavailable at %q: %s", heading, text)
	}
	return assets[0].Files[0].Path
}

func goalAssetReads(t *testing.T, req codex.Request, original string, own bool) codex.Response {
	text := requestText(req)
	requireText(t, text, "# Goal review evidence", "original decision", "original choice", "fix decision")
	if path := goalAssetPath(t, text, "# Asset manifest: t1\n\n"); path != original {
		t.Fatalf("original snapshot alias changed: %s, want %s", path, original)
	}
	items := []codex.Item{toolCall("read_file", map[string]any{"path": original})}
	if own {
		items = append(items, toolCall("read_file", map[string]any{"path": goalAssetPath(t, text, "# Asset manifest\n\n")}))
		items[1].CallID = "read-own"
	}
	return response(items...)
}

func requireGoalAssetOutputs(t *testing.T, req codex.Request, own bool) {
	requireAssetOutput(t, req, "original fixed source")
	if own {
		requireAssetOutput(t, req, "new fix source")
	}
}

func requireAssetOutput(t *testing.T, req codex.Request, want string) {
	for _, item := range req.Items {
		if item.Kind == "function_call_output" && strings.Contains(item.Output, want) {
			return
		}
	}
	t.Errorf("snapshot not read (%s): %+v", want, req.Items)
}
