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
	"github.com/almightie0214/igor-theora/core/store"
)

func TestGoalReviewIndex(t *testing.T) {
	t.Parallel()
	t.Run("80-tasks-index-and-no-round-reattach", parallelFixtureBubble(checkGoalReviewIndex80Tasks))
	t.Run("chain-min-window-520k", checkGoalReviewChainMinWindow)
	t.Run("diff-tool-authorized-ranges", parallelFixtureBubble(checkGoalReviewDiffAuthorization))
	t.Run("performance-no-extra-db-or-git", parallelFixtureBubble(checkGoalReviewIndexPerformance))
}

func seedIndexedGoalTasks(t *testing.T, count int, withDecisions func(int) bool, readTables ...string) (*fixture, map[string]agent.DiffRange) {
	t.Helper()
	tasks := make([]graph.Task, count)
	for i := range count {
		id := fmt.Sprintf("t%02d", i+1)
		tasks[i] = graph.Task{ID: id, Touches: []string{fmt.Sprintf("pkg%02d/", i+1)}, Allowed: []string{fmt.Sprintf("pkg%02d/", i+1)}}
	}
	f := newFixture(t, tasks, nil, readTables...)
	clearSelection(t, f)
	longSpec := strings.Repeat("상세사양본문가나다라", 80)
	longDecision := strings.Repeat("결정기록전문가나다라", 80)
	ranges := make(map[string]agent.DiffRange, count)
	prev := f.base
	for i := range count {
		id := fmt.Sprintf("t%02d", i+1)
		spec := fmt.Sprintf("TASK_SPEC_BODY_MARKER_%s %s", id, longSpec)
		scopeSQL(t, f, "UPDATE tasks SET title=?, spec=? WHERE goal_id='g1' AND id=?", fmt.Sprintf("Task %02d title", i+1), spec, id)
		files := map[string]string{
			fmt.Sprintf("pkg%02d/a.go", i+1): fmt.Sprintf("package pkg%02d\n", i+1),
			fmt.Sprintf("pkg%02d/b.go", i+1): fmt.Sprintf("package pkg%02d\n", i+1),
			fmt.Sprintf("pkg%02d/c.go", i+1): fmt.Sprintf("package pkg%02d\n", i+1),
		}
		next := f.commit(files)
		seedIndexedTaskDone(t, f, id, prev, next, withDecisions(i), longDecision)
		ranges[id] = agent.DiffRange{From: prev, To: next}
		prev = next
	}
	f.moveMain(prev)
	return f, ranges
}

func seedIndexedTaskDone(t *testing.T, f *fixture, taskID, from, to string, hasDecision bool, longDecision string) {
	t.Helper()
	f.transition(taskID, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition(taskID, graph.Event{Kind: graph.AttemptStarted})
	implID := writeMissedRun(f, taskID, 1, "implement", "succeeded", "", `{"summary":"done"}`)
	if hasDecision {
		d := store.Decision{
			RunID: implID, Goal: "g1", Task: taskID, Attempt: 1, Round: 1, CallID: "dec-" + taskID,
			Situation: "DECISION_BODY_MARKER_" + taskID + " " + longDecision,
			Choice:    "DECISION_CHOICE_MARKER_" + taskID + " " + longDecision,
			Reason:    "DECISION_REASON_MARKER_" + taskID + " " + longDecision,
		}
		if _, err := f.db.RecordDecision(f.ctx, d, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if err := f.e.withDecisionLock(f.ctx, graph.TaskRef{GoalID: "g1", ID: taskID}, func() error {
			_, err := f.e.publishDecisions(f.ctx, graph.TaskRef{GoalID: "g1", ID: taskID})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	writeMissedRun(f, taskID, 1, "review", "succeeded", "", `{"verdict":"pass"}`)
	writeMissedRun(f, taskID, 1, "merge", "succeeded", "", `{"expected_old":"`+from+`","new":"`+to+`"}`)
	f.transition(taskID, graph.Event{Kind: graph.AttemptMerged, Commit: to})
}

func setChain520k(f *fixture) {
	reviewer := Role{
		Provider: "codex", Model: "reviewer", ContextTokens: 1000000,
		Fallback: []codex.Target{{Provider: "codex", Model: "reviewer-small", ContextTokens: 520000}},
	}
	impl := Role{
		Provider: "codex", Model: "implementer", ContextTokens: 1000000,
		Fallback: []codex.Target{{Provider: "codex", Model: "implementer-small", ContextTokens: 520000}},
	}
	f.deps.Roles.Reviewer, f.deps.Roles.Implementer = reviewer, impl
	f.e.deps.Roles.Reviewer, f.e.deps.Roles.Implementer = reviewer, impl
}

func checkGoalReviewIndex80Tasks(t *testing.T) {
	f, ranges := seedIndexedGoalTasks(t, 80, func(i int) bool { return i != 79 })
	setChain520k(f)
	var goalPacket, fixReviewPacket string
	var implRound1, implRound2 codex.Request
	reviewRound := 0
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		text := req.Items[0].Text
		if strings.Contains(text, "# Goal review\n") {
			goalPacket = text
			return goalFileFindings("pkg01/a.go"), nil
		}
		reviewRound++
		fixReviewPacket = text
		if reviewRound == 1 {
			return response(toolCall("submit_review", agent.Review{
				Verdict: "changes_requested",
				Findings: []agent.Finding{{
					Severity: "blocking", File: "pkg01/a.go", Summary: "Needs second round",
					Reason: "Still missing check", Trigger: "Inspect pkg01/a.go", Rule: "DESIGN §14", Reraises: 1,
				}},
				Summary: "Second round required",
				Prior:   []agent.PriorFinding{{Finding: 1, Resolved: false, Reason: "Needs follow-up"}},
			})), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			implRound1 = req
		} else {
			implRound2 = req
		}
		return response(
			toolCall("write_file", map[string]any{"path": "pkg01/a.go", "content": fmt.Sprintf("package pkg01 // fix %d\n", n)}),
			toolCall("submit", map[string]any{
				"summary":      fmt.Sprintf("Fix round %d", n+1),
				"tests_run":    []string{},
				"dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "verified against index"}},
			}),
		), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	assert80TaskIndexPacket(t, f, goalPacket, ranges, false)
	assert80TaskIndexPacket(t, f, fixReviewPacket, ranges, true)
	assert80TaskIndexPacket(t, f, implRound1.Items[0].Text, ranges, true)
	assertNoRoundEvidenceDuplication(t, implRound1, implRound2)
	// Confirm reviewAssetSpec itself never duplicates evidence onto RoundMessage even with Prior set.
	probe := agent.Spec{Packet: "base", RoundMessage: "# Round 2\n", Prior: &agent.Conversation{}}
	reviewAssetSpec(&attemptState{goalAssetText: "\n# Goal review evidence\nindex"}, &probe)
	if strings.Contains(probe.RoundMessage, "# Goal review evidence") || strings.Contains(probe.Packet, "# Goal review evidence") {
		t.Fatalf("reviewAssetSpec duplicated evidence on prior conversation: packet=%q round=%q", probe.Packet, probe.RoundMessage)
	}
}

func assert80TaskIndexPacket(t *testing.T, f *fixture, packet string, ranges map[string]agent.DiffRange, evidence bool) {
	t.Helper()
	if packet == "" {
		t.Fatal("missing packet")
	}
	if !agent.CompactionFits(utf8.RuneCountInString(packet), 520000, agent.AgentDefaultCharsPerToken) {
		t.Fatalf("packet (%d runes) exceeds compactionFits for 520k window", utf8.RuneCountInString(packet))
	}
	for _, forbidden := range []string{"TASK_SPEC_BODY_MARKER_", "DECISION_BODY_MARKER_", "DECISION_CHOICE_MARKER_", "DECISION_REASON_MARKER_", "pkg01/b.go", "pkg80/c.go", "# Files now", "# Task merges"} {
		if strings.Contains(packet, forbidden) {
			t.Fatalf("indexed packet leaked %q", forbidden)
		}
	}
	if evidence {
		requireText(t, packet, "# Goal review evidence")
	}
	indexPath := filepath.Join(f.dir, ".theora", "goal-review", "g1", "index.md")
	t01Dec := filepath.Join(f.dir, ".theora", "decisions", "g1", "t01.md")
	t80Dec := filepath.Join(f.dir, ".theora", "decisions", "g1", "t80.md")
	r1, r80 := ranges["t01"], ranges["t80"]
	requireText(t, packet,
		"# Task index", "# How to inspect", "diff", "read_file", indexPath,
		fmt.Sprintf("- t01 %s..%s | Task 01 title | files: 3 | decisions: %s", r1.From, r1.To, t01Dec),
		fmt.Sprintf("- t80 %s..%s | Task 80 title | files: 3\n", r80.From, r80.To),
	)
	if strings.Contains(packet, t80Dec) {
		t.Fatalf("task without decisions listed decision path: %s", t80Dec)
	}
	data, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("read published index file: %v", err)
	}
	requireText(t, string(data), "# Changed files", "pkg01/a.go", "pkg80/c.go", "TASK_SPEC_BODY_MARKER_t01", "TASK_SPEC_BODY_MARKER_t80")
}

func assertNoRoundEvidenceDuplication(t *testing.T, round1, round2 codex.Request) {
	t.Helper()
	if len(round1.Items) < 2 || len(round2.Items) <= len(round1.Items) {
		t.Fatalf("missing round messages: r1=%d r2=%d", len(round1.Items), len(round2.Items))
	}
	evidenceCount := 0
	for i, item := range round2.Items {
		if i == 0 {
			evidenceCount += strings.Count(item.Text, "# Goal review evidence")
			continue
		}
		if strings.Contains(item.Text, "# Goal review evidence") || strings.Contains(item.Text, "# Task index") {
			t.Fatalf("round item %d duplicated goal review evidence: %s", i, item.Text)
		}
	}
	if evidenceCount != 1 {
		t.Fatalf("expected # Goal review evidence exactly once in first packet, got %d", evidenceCount)
	}
}

func checkGoalReviewChainMinWindow(t *testing.T) {
	t.Parallel()
	t.Run("goal-review-overflow", parallelFixtureBubble(checkGoalReviewChainOverflow))
	t.Run("goal-review-in-limit", parallelFixtureBubble(checkGoalReviewChainInLimit))
	t.Run("goal-fix-implement-overflow", parallelFixtureBubble(checkGoalFixImplementOverflow))
	t.Run("goal-fix-review-overflow", parallelFixtureBubble(checkGoalFixReviewOverflow))
}

func checkGoalReviewChainOverflow(t *testing.T) {
	f, _ := seedIndexedGoalTasks(t, 2, func(int) bool { return false })
	setChain520k(f)
	// Exceeds 520k compaction low-water (~135,200 runes at 1.3) while fitting the 1M primary.
	updateGoalDesign(t, f, strings.Repeat("설", 140000))
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool {
		runs := runsAt(f.runs("goal-review"), "goal_review")
		return len(runs) == 2 && runs[1].Status == "failed"
	})
	f.waitJobs()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 2 || runs[0].Failure != graph.ContextOverflow || runs[1].Failure != graph.ContextOverflow {
		t.Fatalf("chain overflow runs = %+v", runs)
	}
	if calls := f.provider.count("goal-review/reviewer"); calls != 0 {
		t.Fatalf("overflow called reviewer %d times, want 0", calls)
	}
	requireText(t, runs[0].Result, `"error"`, "520000")
}

func checkGoalReviewChainInLimit(t *testing.T) {
	f, _ := seedIndexedGoalTasks(t, 2, func(int) bool { return false })
	setChain520k(f)
	updateGoalDesign(t, f, strings.Repeat("설", 100000))
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	if calls := f.provider.count("goal-review/reviewer"); calls != 1 || f.task("goal-review").Status != graph.Done {
		t.Fatalf("in-limit review failed: calls=%d task=%+v", calls, f.task("goal-review"))
	}
}

func runInitialGoalReviewForFix(t *testing.T, f *fixture) {
	t.Helper()
	f.provider.set("goal-review/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return goalFileFindings("pkg01/a.go"), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool { return f.e.goalReview != nil })
	f.waitJobs()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatalf("initial goal_review = %+v", runs)
	}
}

func checkGoalFixImplementOverflow(t *testing.T) {
	f, _ := seedIndexedGoalTasks(t, 2, func(int) bool { return false })
	setChain520k(f)
	runInitialGoalReviewForFix(t, f)
	// Make goal design exceed 520k low-water before fix implement runs.
	scopeSQL(t, f, "UPDATE goals SET design=? WHERE id='g1'", strings.Repeat("구", 140000))
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("goal-review"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) })
	if failure(err) != graph.ContextOverflow {
		t.Fatalf("goal fix implement overflow = %v, want context_overflow", err)
	}
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
	if calls := f.provider.count("goal-review/implementer"); calls != 0 {
		t.Fatalf("overflow called implementer %d times, want 0", calls)
	}
	runs := runsAt(f.runs("goal-review"), "implement")
	if len(runs) != 1 || runs[0].Failure != graph.ContextOverflow {
		t.Fatalf("implement overflow run = %+v", runs)
	}
	requireText(t, runs[0].Result, `"error"`, "520000")
}

func checkGoalFixReviewOverflow(t *testing.T) {
	f, _ := seedIndexedGoalTasks(t, 2, func(int) bool { return false })
	setChain520k(f)
	runInitialGoalReviewForFix(t, f)
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("goal-review"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	a.submit = &agent.Submit{Summary: strings.Repeat("요", 140000), TestsRun: []string{}}
	a.candidate = a.base
	beforeCalls := f.provider.count("goal-review/reviewer")
	err := f.e.stage(f.ctx, a, "review", func() error { return f.e.review(f.ctx, a) })
	if failure(err) != graph.ContextOverflow {
		t.Fatalf("goal fix review overflow = %v, want context_overflow", err)
	}
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
	if calls := f.provider.count("goal-review/reviewer"); calls != beforeCalls {
		t.Fatalf("overflow called fix reviewer %d extra times, want 0", calls-beforeCalls)
	}
	runs := runsAt(f.runs("goal-review"), "review")
	if len(runs) != 1 || runs[0].Failure != graph.ContextOverflow {
		t.Fatalf("fix review overflow run = %+v", runs)
	}
	requireText(t, runs[0].Result, `"error"`, "520000")
}

func updateGoalDesign(t *testing.T, f *fixture, design string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"id": "g1", "goal": map[string]any{"design": design}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.UpdateGoal(f.ctx, raw, "human"); err != nil {
		t.Fatal(err)
	}
}

func checkGoalReviewDiffAuthorization(t *testing.T) {
	f, ranges := seedIndexedGoalTasks(t, 2, func(int) bool { return false })
	t1Span := ranges["t01"]
	var sawGoalDiff, sawFixDiff bool
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		isGoal := strings.Contains(req.Items[0].Text, "# Goal review\n")
		if len(req.Items) == 1 {
			good := toolCall("diff", map[string]any{"from": t1Span.From, "to": t1Span.To})
			good.CallID = "diff-good"
			bad := toolCall("diff", map[string]any{"from": t1Span.From, "to": "unauthorized-commit"})
			bad.CallID = "diff-bad"
			return response(good, bad), nil
		}
		goodOut, badOut := toolOutputByID(req, "diff-good"), toolOutputByID(req, "diff-bad")
		if strings.Contains(goodOut, "authorized pair") || strings.Contains(goodOut, "tool_denied") {
			t.Errorf("authorized index range was rejected (goal=%t): %q", isGoal, goodOut)
		}
		if !strings.Contains(badOut, "authorized pair") {
			t.Errorf("unauthorized range was not rejected (goal=%t): %q", isGoal, badOut)
		}
		if isGoal {
			sawGoalDiff = true
			return goalFileFindings("pkg01/a.go"), nil
		}
		sawFixDiff = true
		return passPacketReview(req), nil
	})
	f.provider.set("goal-review/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(
			toolCall("write_file", map[string]any{"path": "pkg01/a.go", "content": "package pkg01 // diff test\n"}),
			toolCall("submit", map[string]any{
				"summary":      "Fix after diff check",
				"tests_run":    []string{},
				"dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "verified diff"}},
			}),
		), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	if !sawGoalDiff || !sawFixDiff {
		t.Fatalf("did not verify both diff authorizations: goal=%t fix=%t", sawGoalDiff, sawFixDiff)
	}
}

func toolOutputByID(req codex.Request, callID string) string {
	for _, item := range req.Items {
		if item.Kind == "function_call_output" && item.CallID == callID {
			return item.Output
		}
	}
	return ""
}

func checkGoalReviewIndexPerformance(t *testing.T) {
	f, _ := seedIndexedGoalTasks(t, 20, func(int) bool { return true }, "decisions")
	readCounts := installReadCounters(t, f, "decisions")
	beforeGit := len(f.calls("ChangedFiles"))
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	packet, merges, err := f.e.goalReviewPacket(f.ctx, goal, f.head(), nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &attemptState{task: f.task("goal-review"), goalMerges: merges}
	if _, _, err := f.e.goalReviewAssets(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	counts := readCounts()
	if counts["decisions"] != 1 {
		t.Fatalf("decisions table reads = %d for 20 tasks, want 1", counts["decisions"])
	}
	if got := len(f.calls("ChangedFiles")) - beforeGit; got != 20 {
		t.Fatalf("ChangedFiles calls = %d for 20 tasks, want 20 (no extra git calls)", got)
	}
	// Goal fix review reusing loaded goalMerges must make 0 additional ChangedFiles calls.
	beforeFixGit := len(f.calls("ChangedFiles"))
	if err := f.e.goalFixAssets(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := len(f.calls("ChangedFiles")) - beforeFixGit; got != 0 {
		t.Fatalf("goalFixAssets made %d extra ChangedFiles calls", got)
	}
	if !strings.Contains(packet, "# Task index") {
		t.Fatal("missing # Task index")
	}
}
