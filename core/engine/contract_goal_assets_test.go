package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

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

func TestGoalReviewPacketBounds(t *testing.T) {
	t.Parallel()
	t.Run("no-advisor-history-and-bounded-decisions", parallelFixtureBubble(checkGoalReviewPacketBounds))
	t.Run("packet-overflow-skips-model", parallelFixtureBubble(checkGoalReviewPacketOverflow))
}

func checkGoalReviewPacketBounds(t *testing.T) {
	tasks := []graph.Task{
		{ID: "t1", Touches: []string{"t1.txt"}},
		{ID: "t2", Touches: []string{"t2.txt"}},
	}
	f := newFixture(t, tasks, nil)
	f.e.deps.Roles.Reviewer.ContextTokens = 20000
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	selectExecution(t, f, "task", "start", "g1/t2")
	var taskReviewPacket string
	for _, id := range []string{"t1", "t2"} {
		taskID := id
		installBoundedTaskScripts(t, f, taskID, func(text string) {
			if taskID == "t1" {
				taskReviewPacket = text
			}
		})
	}
	if err := f.db.Tell(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "TASK_INPUT_SECRET_MARKER", "human"); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool { return f.task("t1").Status == graph.Done && f.task("t2").Status == graph.Done })
	// Task-unit review must keep advisor history, task inputs, and full decision reasons.
	requireText(t, taskReviewPacket, "# Advisor history", "ADVISOR_SECRET_HISTORY_MARKER", "TASK_INPUT_SECRET_MARKER", "DECISION_REASON_SECRET_MARKER")
	// Remove t2's published decision file to prove Goal review does not re-publish completed Tasks.
	t2DecisionFile := filepath.Join(f.dir, ".theora", "decisions", "g1", "t2.md")
	if err := os.Remove(t2DecisionFile); err != nil {
		t.Fatal(err)
	}
	var goalPacket, fixPacket string
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			return advisorReply(id, "ok"), nil
		}
		text := requestText(req)
		if strings.Contains(text, "# Goal review\n") {
			goalPacket = text
			return rejectReview(), nil
		}
		fixPacket = text
		return passPacketReview(req), nil
	})
	f.provider.set("goal-review/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("record_decision", map[string]any{"situation": "goal fix sit", "choice": "goal fix ch", "reason": "goal fix reason"})), nil
		}
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "goal fix body\n"}), toolCall("submit", map[string]any{"summary": "Goal fix", "tests_run": []string{}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "verified goal review evidence"}}})), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	if _, err := os.Stat(t2DecisionFile); !os.IsNotExist(err) {
		t.Fatalf("goal review re-published completed task decisions: %v", err)
	}
	assertBoundedGoalDecisions(t, goalPacket, goalDecisionsBudget(20000), filepath.Join(f.dir, ".theora", "decisions", "g1"))
	assertBoundedGoalDecisions(t, fixPacket, goalDecisionsBudget(20000), filepath.Join(f.dir, ".theora", "decisions", "g1"))
	requireText(t, fixPacket, "goal fix sit", "goal fix ch")
}

func installBoundedTaskScripts(t *testing.T, f *fixture, taskID string, onReview func(string)) {
	longBody := strings.Repeat("결정내용가나다라", 40)
	f.provider.set(taskID+"/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			items := make([]codex.Item, 0, 6)
			for i := 0; i < 5; i++ {
				item := toolCall("record_decision", map[string]any{
					"situation": fmt.Sprintf("%s-sit-%d %s", taskID, i, longBody),
					"choice":    fmt.Sprintf("%s-choice-%d %s", taskID, i, longBody),
					"reason":    "DECISION_REASON_SECRET_MARKER " + longBody,
				})
				item.CallID = fmt.Sprintf("%s-dec-%d", taskID, i)
				items = append(items, item)
			}
			ask := toolCall("ask_reviewer", map[string]any{
				"question": "ADVISOR_SECRET_HISTORY_MARKER " + strings.Repeat("검토질문", 200),
				"context":  strings.Repeat("질문맥락", 200),
			})
			ask.CallID = taskID + "-ask"
			items = append(items, ask)
			return response(items...), nil
		}
		return writeSubmit(taskID+".txt", taskID+" body\n"), nil
	})
	f.provider.set(taskID+"/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			return response(toolCall("submit_advice", map[string]any{
				"request_id": id, "verdict": "ok",
				"message": "ADVISOR_SECRET_HISTORY_MARKER " + strings.Repeat("검토답변", 200),
			})), nil
		}
		onReview(requestText(req))
		return passPacketReview(req), nil
	})
}

func assertBoundedGoalDecisions(t *testing.T, packet string, budget int, decisionDir string) {
	t.Helper()
	if packet == "" {
		t.Fatal("missing packet")
	}
	for _, forbidden := range []string{"ADVISOR_SECRET_HISTORY_MARKER", "TASK_INPUT_SECRET_MARKER", "DECISION_REASON_SECRET_MARKER"} {
		if strings.Contains(packet, forbidden) {
			t.Fatalf("goal packet leaked %q", forbidden)
		}
	}
	if strings.Contains(packet, "# Goal review\n") && strings.Contains(packet, "# Advisor history") {
		t.Fatal("initial goal review packet contains # Advisor history")
	}
	_, section, ok := strings.Cut(packet, "\n# Decisions: ")
	if !ok {
		t.Fatalf("missing compact decisions section in packet")
	}
	section = "\n# Decisions: " + section
	if cut, _, found := strings.Cut(section, "\n# Asset manifest:"); found {
		section = cut
	}
	if got := utf8.RuneCountInString(section); got > budget {
		t.Fatalf("goal decisions section = %d runes, want <= %d", got, budget)
	}
	requireText(t, section, "건 생략", "read_file", decisionDir)
}

func checkGoalReviewPacketOverflow(t *testing.T) {
	f := newFixture(t, twoReviewTasks(), nil)
	f.e.deps.Roles.Reviewer.ContextTokens = 4000
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	selectExecution(t, f, "task", "start", "g1/t2")
	f.until(func() bool { return f.task("t1").Status == graph.Done && f.task("t2").Status == graph.Done })
	raw, err := json.Marshal(map[string]any{"id": "g1", "goal": map[string]any{"design": strings.Repeat("가나다라", 700)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.UpdateGoal(f.ctx, raw, "human"); err != nil {
		t.Fatal(err)
	}
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool {
		runs := runsAt(f.runs("goal-review"), "goal_review")
		return len(runs) == 2 && runs[1].Status == "failed"
	})
	f.waitJobs()
	f.tick()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 2 || runs[0].Failure != graph.ContextOverflow || runs[1].Failure != graph.ContextOverflow {
		t.Fatalf("overflow runs = %+v", runs)
	}
	if calls := f.provider.count("goal-review/reviewer"); calls != 0 {
		t.Fatalf("overflow called reviewer model %d times, want 0", calls)
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	if err != nil || len(notices) != 1 || notices[0].Failure != string(graph.ContextOverflow) || notices[0].SourceRun != runs[1].ID {
		t.Fatalf("overflow stop notice = %+v err=%v", notices, err)
	}
	// Raising reviewer context window and restarting must invoke the model and finish.
	f.e.deps.Roles.Reviewer.ContextTokens = 166667
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	if f.provider.count("goal-review/reviewer") != 1 || f.task("goal-review").Status != graph.Done {
		t.Fatalf("restart after raising window failed: calls=%d task=%+v", f.provider.count("goal-review/reviewer"), f.task("goal-review"))
	}
}
