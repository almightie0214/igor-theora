package engine

import (
	"context"
	"crypto/sha256"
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
	t.Run("capture-restart-refreshes-implementer-guide", parallelFixtureBubble(checkGoalFixRestartImplementerGuide))
	t.Run("chain-min-window-520k", checkGoalReviewChainMinWindow)
	t.Run("diff-tool-authorized-ranges", parallelFixtureBubble(checkGoalReviewDiffAuthorization))
	t.Run("performance-no-extra-db-or-git", parallelFixtureBubble(checkGoalReviewIndexPerformance))
	t.Run("spec-min-context-tokens", checkSpecMinContextTokens)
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
	assert80TaskIndexPacket(t, f, goalPacket, ranges, "reviewer", false)
	assert80TaskIndexPacket(t, f, fixReviewPacket, ranges, "reviewer", true)
	assert80TaskIndexPacket(t, f, implRound1.Items[0].Text, ranges, "implementer", true)
	assertNoRoundEvidenceDuplication(t, implRound1, implRound2)
	// Confirm reviewAssetSpec itself never duplicates evidence onto RoundMessage even with Prior set.
	probe := agent.Spec{Packet: "base", RoundMessage: "# Round 2\n", Prior: &agent.Conversation{}}
	reviewAssetSpec(&attemptState{goalAssetText: "\n# Goal review evidence\nindex"}, &probe)
	if strings.Contains(probe.RoundMessage, "# Goal review evidence") || strings.Contains(probe.Packet, "# Goal review evidence") {
		t.Fatalf("reviewAssetSpec duplicated evidence on prior conversation: packet=%q round=%q", probe.Packet, probe.RoundMessage)
	}
}

func assert80TaskIndexPacket(t *testing.T, f *fixture, packet string, ranges map[string]agent.DiffRange, role string, evidence bool) {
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
	if role == "implementer" {
		requireText(t, packet, "`run` 도구", `["git","diff","<from>..<to>"]`)
		if strings.Contains(packet, "`diff` 도구") {
			t.Fatalf("implementer packet instructed unavailable diff tool")
		}
	} else {
		requireText(t, packet, "`diff` 도구")
		if strings.Contains(packet, `["git","diff","<from>..<to>"]`) {
			t.Fatalf("reviewer packet instructed implementer git diff command")
		}
	}
	indexPath := filepath.Join(f.dir, ".theora", "goal-review", "g1", "index.md")
	t01Dec := filepath.Join(f.dir, ".theora", "decisions", "g1", "t01.md")
	t80Dec := filepath.Join(f.dir, ".theora", "decisions", "g1", "t80.md")
	r1, r80 := ranges["t01"], ranges["t80"]
	requireText(t, packet,
		"# Task index", "# How to inspect", "read_file", indexPath,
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
	t.Run("goal-review-fixed-prompt-deduction", parallelFixtureBubble(checkGoalReviewFixedPromptDeduction))
	t.Run("goal-review-in-limit-compacts", parallelFixtureBubble(checkGoalReviewInLimitCompacts))
	t.Run("goal-fix-implement-overflow", parallelFixtureBubble(checkGoalFixImplementOverflow))
	t.Run("goal-fix-implement-fixed-prompt-deduction", parallelFixtureBubble(checkGoalFixImplementFixedPromptDeduction))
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

func writeLargeReviewerContract(f *fixture) {
	// ~39,000 ASCII runes (~30,000 tokens at 1.3 ratio), within the 64 KiB contract cap.
	f.write(filepath.Join(".theora", "roles", "reviewer", "agent.md"), strings.Repeat("Follow the reviewer contract. ", 1300))
}

func checkGoalReviewFixedPromptDeduction(t *testing.T) {
	f, _ := seedIndexedGoalTasks(t, 2, func(int) bool { return false })
	setChain520k(f)
	writeLargeReviewerContract(f)
	// 128,000 runes fits raw CompactionFits(128000, 520000, 1.3) (<= 135,200),
	// but exceeds itemWindow low-water once fixed instructions and tools are deducted.
	design := strings.Repeat("설", 128000)
	if !agent.CompactionFits(utf8.RuneCountInString(design)+1000, 520000, agent.AgentDefaultCharsPerToken) {
		t.Fatal("fixture assumption broken: design must fit raw 520k window before fixed-prompt deduction")
	}
	updateGoalDesign(t, f, design)
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool {
		runs := runsAt(f.runs("goal-review"), "goal_review")
		return len(runs) == 2 && runs[1].Status == "failed"
	})
	f.waitJobs()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 2 || runs[0].Failure != graph.ContextOverflow || runs[1].Failure != graph.ContextOverflow {
		t.Fatalf("fixed-prompt deduction overflow runs = %+v", runs)
	}
	if calls := f.provider.count("goal-review/reviewer"); calls != 0 {
		t.Fatalf("overflow after fixed-prompt deduction called reviewer %d times, want 0", calls)
	}
	requireText(t, runs[0].Result, `"error"`, "item window", "520000")
}

func checkGoalReviewInLimitCompacts(t *testing.T) {
	f, _ := seedIndexedGoalTasks(t, 2, func(int) bool { return false })
	setChain520k(f)
	writeLargeReviewerContract(f)
	// Inside 520k itemWindow low-water (~124k runes after ~45k fixed prompt runes).
	updateGoalDesign(t, f, strings.Repeat("설", 118000))
	a, spec := buildGoalReviewSpecForTest(t, f)
	if err := f.e.checkGoalSpecSize(a, spec); err != nil {
		t.Fatalf("in-limit spec rejected before compaction: %v", err)
	}
	compactions, sawCheckpoint := runGoalReviewCompactionCheck(t, f, spec)
	if compactions != 1 || !sawCheckpoint {
		t.Fatalf("in-limit spec did not survive compaction: compactions=%d checkpoint=%t", compactions, sawCheckpoint)
	}
	f.provider.set("goal-review/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return passReview(), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 1 || runs[0].Status != "succeeded" || f.task("goal-review").Status != graph.Done {
		t.Fatalf("in-limit engine goal_review failed: runs=%+v task=%+v", runs, f.task("goal-review"))
	}
}

func buildGoalReviewSpecForTest(t *testing.T, f *fixture) (*attemptState, agent.Spec) {
	t.Helper()
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	reviewTask := f.task("goal-review")
	packet, merges, err := f.e.goalReviewPacket(f.ctx, goal, reviewTask, f.head())
	if err != nil {
		t.Fatal(err)
	}
	a := &attemptState{task: reviewTask, stage: "goal_review", goalMerges: merges}
	assets, assetRoot, err := f.e.goalReviewAssets(f.ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	a.assetRoot = assetRoot
	spec := f.e.agentSpec(f.ctx, a, "reviewer")
	spec.Packet, spec.DiffRanges, spec.OutputDir, spec.Worktree, spec.Sink = packet+assets, goalMergeRanges(merges), "", "", nil
	return a, spec
}

func runGoalReviewCompactionCheck(t *testing.T, f *fixture, spec agent.Spec) (int, bool) {
	t.Helper()
	indexPath := filepath.Join(f.dir, ".theora", "goal-review", "g1", "index.md")
	turns, compactions, sawCheckpoint := 0, 0, false
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !agent.CheckpointRequest(req) {
			t.Errorf("unexpected non-checkpoint request without task ID: %+v", req.Items)
		}
		compactions++
		return response(codex.Item{Kind: "message", Role: "assistant", Text: `{"decisions":[],"open_findings":[],"blockers":[],"remaining_work":[],"notes":["compacted"]}`}), nil
	})
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		turns++
		switch turns {
		case 1:
			resp := response(
				codex.Item{Kind: "message", Role: "assistant", Text: strings.Repeat("검토분석", 400)},
				toolCall("read_file", map[string]any{"path": indexPath}),
			)
			resp.Agent = true
			return resp, nil
		case 2:
			call := toolCall("read_file", map[string]any{"path": indexPath, "offset": 1, "limit": 5})
			call.CallID = "read-2"
			resp := response(call)
			resp.Agent = true
			return resp, nil
		case 3:
			return codex.Response{}, &codex.ErrWindowTooSmall{Provider: "codex", Model: "reviewer-small", ContextTokens: 520000}
		default:
			for _, item := range req.Items {
				if strings.HasPrefix(item.Text, "# Checkpoint\n") {
					sawCheckpoint = true
				}
			}
			return passReview(), nil
		}
	})
	res, err := agent.Run(f.ctx, spec)
	if err != nil || res.Review == nil || res.Review.Verdict != "pass" {
		t.Fatalf("in-limit compaction run failed: err=%v review=%+v", err, res.Review)
	}
	return compactions, sawCheckpoint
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

func checkGoalFixImplementFixedPromptDeduction(t *testing.T) {
	f, _ := seedIndexedGoalTasks(t, 2, func(int) bool { return false })
	setChain520k(f)
	f.write(filepath.Join(".theora", "roles", "implementer", "agent.md"), strings.Repeat("Follow the implementer contract. ", 1200))
	runInitialGoalReviewForFix(t, f)
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("goal-review"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	designOK(t, f.e.goalFixInput(f.ctx, a))
	unbound := f.e.agentSpec(f.ctx, a, "implementer")
	bound := unbound
	q := f.e.bindAdvisors(&bound, a)
	q.bindProducers(&bound)
	f.e.bindAnswerWait(&bound, a, q)
	_, _, itemUnbound, err := agent.InitialRequestFits(unbound, 520000, agent.AgentDefaultCharsPerToken)
	designOK(t, err)
	_, protBound, itemBound, err := agent.InitialRequestFits(bound, 520000, agent.AgentDefaultCharsPerToken)
	designOK(t, err)
	if itemBound >= itemUnbound {
		t.Fatalf("binding ask_reviewer and wait_answer did not reduce itemWindow: bound=%d unbound=%d", itemBound, itemUnbound)
	}
	// Land strictly between the bound (with ask_reviewer+wait_answer) and unbound itemWindow limits.
	maxBound := int(float64(itemBound) * 0.20 * agent.AgentDefaultCharsPerToken)
	maxUnbound := int(float64(itemUnbound) * 0.20 * agent.AgentDefaultCharsPerToken)
	target := (maxBound + maxUnbound) / 2
	if agent.CompactionFits(target, itemBound, agent.AgentDefaultCharsPerToken) || !agent.CompactionFits(target, itemUnbound, agent.AgentDefaultCharsPerToken) {
		t.Fatalf("gap assumption broken: target=%d bound=%d unbound=%d", target, itemBound, itemUnbound)
	}
	scopeSQL(t, f, "UPDATE goals SET design=? WHERE id='g1'", strings.Repeat("구", target-protBound+1))
	a.packet.GoalDesign = strings.Repeat("구", target-protBound+1)
	err = f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) })
	if failure(err) != graph.ContextOverflow {
		t.Fatalf("implementer fixed-prompt gap overflow = %v, want context_overflow", err)
	}
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
	if calls := f.provider.count("goal-review/implementer"); calls != 0 {
		t.Fatalf("overflow called implementer %d times, want 0", calls)
	}
	runs := runsAt(f.runs("goal-review"), "implement")
	if len(runs) != 1 || runs[0].Failure != graph.ContextOverflow {
		t.Fatalf("implementer fixed-prompt overflow run = %+v", runs)
	}
	requireText(t, runs[0].Result, `"error"`, "item window", "520000")
	// Inside the bound itemWindow limit, implementer survives ErrWindowTooSmall(520000) compaction.
	a.conversation = nil
	a.packet.GoalDesign = strings.Repeat("구", maxBound-protBound-3000)
	inLimitSpec := f.e.agentSpec(f.ctx, a, "implementer")
	if err := f.e.checkGoalSpecSize(a, inLimitSpec); err != nil {
		t.Fatalf("in-limit implementer spec rejected: %v", err)
	}
	runImplementerCompactionCheck(t, f, a, inLimitSpec)
}

func runImplementerCompactionCheck(t *testing.T, f *fixture, a *attemptState, spec agent.Spec) {
	t.Helper()
	q := f.e.bindAdvisors(&spec, a)
	q.bindProducers(&spec)
	f.e.bindAnswerWait(&spec, a, q)
	spec.Worktree, spec.Sink = "", nil
	indexPath := filepath.Join(f.dir, ".theora", "goal-review", "g1", "index.md")
	turns, compactions, sawCheckpoint := 0, 0, false
	f.provider.set("/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !agent.CheckpointRequest(req) {
			t.Errorf("unexpected non-checkpoint request: %+v", req.Items)
		}
		compactions++
		return response(codex.Item{Kind: "message", Role: "assistant", Text: `{"decisions":[],"open_findings":[],"blockers":[],"remaining_work":[],"notes":["impl compacted"]}`}), nil
	})
	f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		turns++
		switch turns {
		case 1:
			resp := response(
				codex.Item{Kind: "message", Role: "assistant", Text: strings.Repeat("구현분석", 400)},
				toolCall("read_file", map[string]any{"path": indexPath}),
			)
			resp.Agent = true
			return resp, nil
		case 2:
			call := toolCall("read_file", map[string]any{"path": indexPath, "offset": 1, "limit": 5})
			call.CallID = "read-2"
			resp := response(call)
			resp.Agent = true
			return resp, nil
		case 3:
			return codex.Response{}, &codex.ErrWindowTooSmall{Provider: "codex", Model: "implementer-small", ContextTokens: 520000}
		default:
			for _, item := range req.Items {
				if strings.HasPrefix(item.Text, "# Checkpoint\n") {
					sawCheckpoint = true
				}
			}
			return response(toolCall("submit", map[string]any{"summary": "Compacted fix", "tests_run": []string{}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "verified"}}})), nil
		}
	})
	res, err := agent.Run(f.ctx, spec)
	if err != nil || res.Submit == nil || compactions != 1 || !sawCheckpoint {
		t.Fatalf("in-limit implementer did not survive compaction: err=%v submit=%+v compactions=%d checkpoint=%t", err, res.Submit, compactions, sawCheckpoint)
	}
}

func seedCapturedTaskAsset(t *testing.T, f *fixture, taskID string) {
	t.Helper()
	base := filepath.Join(f.dir, ".theora", "agent-assets", "g1", taskID, "a1")
	rel := "skills/implementer/fixture-only/SKILL.md"
	body := []byte("---\nname: fixture-only\ndescription: fixture\n---\nbody\n")
	if err := os.MkdirAll(filepath.Dir(filepath.Join(base, filepath.FromSlash(rel))), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, filepath.FromSlash(rel)), body, 0o600); err != nil {
		t.Fatal(err)
	}
	fileSum := fmt.Sprintf("%x", sha256.Sum256(body))
	manifest, err := json.Marshal([]reviewAsset{{
		Owner: "1", Kind: "skill", Role: "implementer", Name: "fixture-only", Digest: fileSum,
		Files: []reviewAssetFile{{Path: "{assets}/" + rel, Digest: fileSum}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(manifest))
	result, err := json.Marshal(map[string]string{
		"asset_manifest": string(manifest),
		"asset_root":     base,
		"asset_digest":   digest,
	})
	if err != nil {
		t.Fatal(err)
	}
	runID, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: taskID, Attempt: 1, Round: 1, Stage: "capture", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, runID, "succeeded", "", string(result), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func checkGoalFixRestartImplementerGuide(t *testing.T) {
	f, _ := seedIndexedGoalTasks(t, 2, func(int) bool { return false })
	seedCapturedTaskAsset(t, f, "t01")
	f.provider.set("goal-review/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return goalFileFindings("pkg01/a.go"), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool { return f.e.goalReview != nil })
	f.waitJobs()
	f.provider.set("goal-review/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(
			toolCall("write_file", map[string]any{"path": "pkg01/a.go", "content": "package pkg01 // round 1 fix\n"}),
			toolCall("submit", map[string]any{"summary": "Round 1 fix", "tests_run": []string{}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "initial check"}}}),
		), nil
	})
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("goal-review"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	designOK(t, f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }))
	designOK(t, f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureCandidate(f.ctx, a) }))
	// Simulate process restart after capture so resume enters at capture with a.conversation == nil.
	f.e = New(f.e.deps)
	resumed, err := f.e.resume(f.ctx, f.task("goal-review"))
	if err != nil || resumed == nil || resumed.entry != "capture" || resumed.conversation != nil {
		t.Fatalf("unexpected capture resume state: %+v %v", resumed, err)
	}
	if _, err := f.e.resumeTree(f.ctx, resumed); err != nil {
		t.Fatal(err)
	}
	var round2Packet string
	reviewCalls := 0
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		reviewCalls++
		if reviewCalls == 1 {
			requireText(t, req.Items[0].Text, "# Goal review evidence", "`diff` 도구", "# Asset manifest: t01")
			return rejectReview(1), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		round2Packet = req.Items[0].Text
		return response(
			toolCall("write_file", map[string]any{"path": "pkg01/a.go", "content": "package pkg01 // round 2 fix\n"}),
			toolCall("submit", map[string]any{"summary": "Round 2 fix", "tests_run": []string{}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "rechecked"}}}),
		), nil
	})
	designOK(t, f.e.rounds(f.ctx, resumed))
	requireText(t, round2Packet, "# Goal review evidence", "`run` 도구", `["git","diff","<from>..<to>"]`)
	for _, forbidden := range []string{"`diff` 도구", "# Asset manifest: t01"} {
		if strings.Contains(round2Packet, forbidden) {
			t.Fatalf("round 2 implementer after capture restart inherited reviewer evidence %q", forbidden)
		}
	}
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
	reviewTask := f.task("goal-review")
	packet, merges, err := f.e.goalReviewPacket(f.ctx, goal, reviewTask, f.head())
	if err != nil {
		t.Fatal(err)
	}
	a := &attemptState{task: reviewTask, goalMerges: merges}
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

func checkSpecMinContextTokens(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		spec agent.Spec
		want int
	}{
		{
			name: "agy-only",
			spec: agent.Spec{
				ProviderName: "agy", ContextTokens: 512000,
				Fallback: []codex.Target{{Provider: "agy", ContextTokens: 512000}},
			},
			want: 0,
		},
		{
			name: "agy-primary-with-codex-and-claude",
			spec: agent.Spec{
				ProviderName: "agy", ContextTokens: 512000,
				Fallback: []codex.Target{
					{Provider: "codex", ContextTokens: 872000},
					{Provider: "claude", ContextTokens: 1000000},
				},
			},
			want: 872000,
		},
		{
			name: "codex-primary-with-agy-fallback",
			spec: agent.Spec{
				ProviderName: "codex", ContextTokens: 872000,
				Fallback: []codex.Target{{Provider: "agy", ContextTokens: 512000}},
			},
			want: 872000,
		},
		{
			name: "claudecode-primary-keeps-window",
			spec: agent.Spec{
				ProviderName: "claudecode", ContextTokens: 200000,
				Fallback: []codex.Target{{Provider: "agy", ContextTokens: 512000}},
			},
			want: 200000,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := specMinContextTokens(tc.spec); got != tc.want {
				t.Fatalf("specMinContextTokens(%+v) = %d, want %d", tc.spec, got, tc.want)
			}
		})
	}
}
