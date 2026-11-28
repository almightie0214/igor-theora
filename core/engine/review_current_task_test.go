package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

// A reviewer packet names the current Task authority and every earlier run as history, never a stale snapshot.
func TestReviewCurrentTask(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"updated_scope", "unchanged_scope"} {
		t.Run(name, parallelFixtureBubble(func(t *testing.T) {

			checkReviewCurrentTask(t, name)
		}))
	}
	for _, stage := range []string{"review", "gate"} {
		t.Run("review_evidence/"+stage, parallelFixtureBubble(func(t *testing.T) {
			checkReviewLineageAfterRestart(t, stage)
		}))
	}
	t.Run("review_evidence/held_implement", parallelFixtureBubble(checkReviewLineageAfterSwitch))
	t.Run("execution_evidence", checkReviewExecutionEvidence)
	t.Run("execution_ids", parallelFixtureBubble(checkExecutionIDs))
	t.Run("output_identity_collision", parallelFixtureBubble(checkOutputIdentityCollision))
	t.Run("writer_observation_failure", checkWriterObservationFailures)
	t.Run("reused_provider_id", parallelFixtureBubble(checkReusedExecutionSource))
	t.Run("check_diff_budget", checkReviewDiffBudget)
	t.Run("cause_literal_output", parallelFixtureBubble(checkCauseLiteralOutput))
	for _, kind := range []string{"decision", "question"} {
		t.Run("advisor_literal_output/"+kind, parallelFixtureBubble(func(t *testing.T) { checkOrdinaryAdvisorOutput(t, kind) }))
	}
	for _, tc := range []struct {
		name, file string
		changed    bool
		blocking   bool
	}{
		{"allowed_minor", "t1.txt", false, true},
		{"changed_outside_minor", "companion.txt", true, true},
		{"unchanged_outside_minor", "followup.txt", false, false},
		{"normalized_minor", `.\T1.TXT`, false, true},
	} {
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) {
			checkCurrentReviewScope(t, tc.file, tc.changed, tc.blocking)
		}))
	}
	for _, file := range []string{"", "/absolute.txt", `C:\absolute.txt`, "../outside.txt", `folder\..\outside.txt`} {
		t.Run("invalid_file/"+file, parallelFixtureBubble(func(t *testing.T) {
			checkCurrentReviewFile(t, file)
		}))
	}
}

func checkCurrentReviewFile(t *testing.T, file string) {
	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}}}, nil)
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("submit_review", agent.Review{Verdict: "pass", Summary: "Checked", Prior: []agent.PriorFinding{}, Findings: []agent.Finding{{Severity: "minor", File: file, Summary: "Follow-up", Reason: "Evidence"}}})), nil
		}
		reason := "repository-relative"
		if file == "" {
			reason = "finding requires file"
		}
		requireText(t, req.Items[len(req.Items)-1].Output, "submit_review rejected:", reason)
		return passReview(), nil
	})
	f.done()
	if f.provider.count("T-1/reviewer") != 2 || len(runsAt(f.runs("T-1"), "implement")) != 1 {
		t.Fatalf("invalid file was not corrected within the review: %+v", f.runs("T-1"))
	}
}

func checkReviewCurrentTask(t *testing.T, name string) {
	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}}}, nil)
	a, err := seedCurrentReview(t, f, name)
	if err != nil {
		t.Fatal(err)
	}
	reviewed := false
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		reviewed = true
		checkCurrentReviewRequest(t, req, a, name)
		return passPacketReview(req), nil
	})
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if !reviewed || len(runsAt(f.runs("T-1"), "review")) != 1 {
		t.Fatal("restarted attempt did not complete its reviewer request")
	}
}

func checkCurrentReviewScope(t *testing.T, file string, changed, blocking bool) {
	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}}}, nil)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			initial := "t1.txt"
			if file == "t1.txt" {
				initial = "companion.txt" // Allowed alone must cover an unchanged file.
			}
			out := writeSubmit(initial, "initial\n")
			if changed {
				out.Items = append([]codex.Item{toolCall("write_file", map[string]any{"path": file, "content": "companion\n"})}, out.Items...)
			}
			return out, nil
		}
		requireText(t, requestText(req), "# Round 2", "# Findings", "Scope defect")
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "evidence documented\n"}), toolCall("submit", map[string]any{
			"summary": "Document evidence", "tests_run": []string{},
			"dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "Verified fixture requirement"}},
		})), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		finding := agent.Finding{Severity: "minor", File: file, Summary: "Scope defect", Reason: "Needs evidence"}
		if n == 0 {
			return response(toolCall("submit_review", agent.Review{Verdict: "pass", Findings: []agent.Finding{finding}, Summary: "Checked", Prior: []agent.PriorFinding{}})), nil
		}
		if n == 1 {
			requireText(t, req.Items[len(req.Items)-1].Output, "submit_review rejected:", "blocking", "summary")
			finding.Severity, finding.Rule, finding.Trigger = "blocking", "Evidence required", "Review candidate without evidence"
			return response(toolCall("submit_review", agent.Review{Verdict: "changes_requested", Findings: []agent.Finding{finding}, Summary: "Needs evidence", Prior: []agent.PriorFinding{}})), nil
		}
		return passPacketReview(req), nil
	})
	f.done()
	wantRounds := 1
	if blocking {
		wantRounds = 2
	}
	runs := f.runs("T-1")
	implements, reviews := runsAt(runs, "implement"), runsAt(runs, "review")
	if len(implements) != wantRounds || len(reviews) != wantRounds || f.task("T-1").Attempt != 1 {
		t.Fatalf("scope review rounds: implement=%+v review=%+v task=%+v", implements, reviews, f.task("T-1"))
	}
	if blocking && (reviews[0].Failure != graph.ReviewRejected || implements[1].Round != 2) {
		t.Fatalf("blocking submission did not open a fix round: %+v", runs)
	}
}

func seedCurrentReview(t *testing.T, f *fixture, name string) (*attemptState, error) {
	_, original := seedTaskImplementRun(t, f, "T-1")
	if err := f.db.Tell(f.ctx, ref(original.task), "Only t1.txt is authorized", "human"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.implement(f.ctx, original); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, original, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, original, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, original, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	if name == "updated_scope" {
		patch := `{"id":"G-1","update":[{"id":"T-1","title":"Expanded task","spec":"Allow the approved companion change","allowed":["t1.txt","approved.txt"],"touches":["t1.txt","approved.txt"]}]}`
		if _, err := f.db.UpdateGoal(f.ctx, []byte(patch), "human"); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Tell(f.ctx, ref(original.task), "approved.txt is now authorized", "human"); err != nil {
			t.Fatal(err)
		}
	}
	f.e = New(f.e.deps)
	a, err := f.e.resume(f.ctx, f.task("T-1"))
	if err != nil || a == nil {
		t.Fatalf("restart: %v", err)
	}
	if _, err := f.e.resumeTree(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	return a, nil
}

func checkCurrentReviewRequest(t *testing.T, req codex.Request, a *attemptState, name string) {
	packet := req.Items[0].Text
	requireText(t, packet, "# Goal", "ID: T-1", "base_commit: "+a.base, "Diff: "+a.base+".."+a.candidate, "# Finish", "submit_review")
	if name == "updated_scope" {
		requireText(t, packet, "Title: Expanded task", "Allow the approved companion change", `Allowed paths: ["t1.txt","approved.txt"]`, "# Advisor history", "approved.txt is now authorized")
		current, _, _ := strings.Cut(packet, "# Advisor history")
		for _, old := range []string{"Implement T-1", `Allowed paths: ["t1.txt"]`, "Only t1.txt is authorized"} {
			if strings.Contains(current, old) {
				t.Errorf("stale authority %q in reviewer packet: %s", old, packet)
			}
		}
	}
	if name == "unchanged_scope" {
		requireText(t, packet, "Title: T-1", "Implement T-1", `Allowed paths: ["t1.txt"]`, "# Advisor history", "Only t1.txt is authorized")
	}
}

func checkReviewLineageAfterRestart(t *testing.T, failedStage string) {
	tasks := oneTask()
	check := gateArgs("content", "base.txt", "base\n")
	if failedStage == "review" {
		tasks[0].Checks = [][]string{check}
	}
	f := newFixture(t, tasks, nil)
	if failedStage == "gate" {
		f.setGate(check)
	}
	seedFailedReviewLineage(t, f, failedStage)

	f.e = New(f.deps)
	designOK(t, f.e.Reset(f.ctx))
	a, err := f.e.resume(f.ctx, f.task("T-1"))
	if err != nil || a == nil || a.entry != "capture" || a.round != 3 {
		t.Fatalf("restart from round 3 capture: %+v, %v", a, err)
	}
	wantFindings := 0
	if failedStage == "review" {
		wantFindings = 1
	}
	if len(a.findings) != wantFindings {
		t.Errorf("resume restored the wrong findings: %+v", a.findings)
	}
	reviewed := false
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		reviewed = true
		packet := req.Items[0].Text
		requireText(t, packet, "Diff statistics:\nt1.txt", "# Implementer claims", "Implement task", "# Implementer checks\n\n(없음)")
		_, prior, _ := strings.Cut(packet, "# Prior findings\n\n")
		if wantFindings > 0 {
			requireText(t, packet, `["fixture" "content" "base.txt" "base\n"]: exit 0`)
			requireText(t, prior, `1. {"rule":`, `"severity":"blocking"`, "Check behavior", "Dispositions:\n1. fixed: Documented current candidate", "cause: Missing evidence in the original candidate")
		} else {
			requireText(t, packet, "Candidate checks:\n(없음: 이 후보에서 실행한 후보 전용 검사가 없다)")
			if strings.Contains(prior, "Check behavior") || strings.Contains(prior, "Documented current candidate") {
				t.Error("latest PASS did not retire the earlier findings and dispositions", packet)
			}
		}
		return passPacketReview(req), nil
	})
	out := f.e.runAttempt(f.ctx, a, false)
	if !reviewed || out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("resumed review did not finish: %+v; %s", out, f.log.String())
	}
}

func seedFailedReviewLineage(t *testing.T, f *fixture, failedStage string) {
	t.Helper()
	a := seedSubmittedAttempt(t, f)
	f.write(".theora/roles/cause/agent.md", "Judge only fixed causes.")
	f.write(".theora/roles/cause/tools.md", "Use read-only tools and submit_cause.")
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Cause check") {
			return causeReply(true), nil
		}
		if n == 0 {
			return rejectReview(), nil
		}
		requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "1. fixed: Documented current candidate")
		return passReview(1), nil
	})
	a.entry = "capture"
	recordLineageFailure(t, f, a, graph.ReviewRejected, "review")

	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if currentRoundHasFindings(req) {
			return lineageFixSubmit("broken\n"), nil
		}
		return writeSubmit("base.txt", "base\n"), nil
	})
	a.round, a.feedback = 2, agent.BuildRoundMessage(2, "", a.findings)
	recordLineageFailure(t, f, a, graph.GateFailed, failedStage)
	a.round, a.feedback = 3, agent.BuildRoundMessage(3, a.gateOutput, nil)
	designOK(t, f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }))
	designOK(t, f.e.openStage(f.ctx, a, "capture"))
}

func lineageFixSubmit(content string) codex.Response {
	return response(toolCall("write_file", map[string]string{"path": "base.txt", "content": content}), toolCall("submit", agent.Submit{
		Summary: "Address review", TestsRun: []string{},
		Dispositions: []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Documented current candidate", Cause: "Missing evidence in the original candidate"}},
	}))
}

func checkReviewLineageAfterSwitch(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	s := &testSwitch{}
	f.e.deps.Switch = s
	f.write(".theora/roles/cause/agent.md", "Judge only fixed causes.")
	f.write(".theora/roles/cause/tools.md", "Use read-only tools and submit_cause.")
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		requireText(t, requestText(req), "# Round 2", "Check behavior")
		if n == 1 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		return lineageFixSubmit("fixed\n"), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		packet := req.Items[0].Text
		if n == 0 {
			return rejectReview(), nil
		}
		if strings.Contains(packet, "# Cause check") {
			return causeReply(true), nil
		}
		_, prior, _ := strings.Cut(packet, "# Prior findings\n\n")
		requireText(t, prior, `1. {"rule":`, "Check behavior", "Dispositions:\n1. fixed: Documented current candidate", "cause: Missing evidence in the original candidate")
		requireText(t, packet, "Address review", "# Implementer checks\n\n(없음)")
		return passReview(1), nil
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	s.pending = true
	close(release)
	awaitHeld(f, "T-1", "implement")
	finishHeldReviewSwitch(t, f)

	f.e = New(f.deps)
	f.done()
	runs := f.runs("T-1")
	implements, reviews := runsAt(runs, "implement"), runsAt(runs, "review")
	if len(implements) != 2 || len(reviews) != 2 || reviews[1].Status != "succeeded" || reviews[1].Round != 2 || reviews[1].Worktree != implements[1].Worktree || f.task("T-1").Attempt != 1 {
		t.Fatal("switch did not continue to review in the same round and worktree", runs)
	}
}

func finishHeldReviewSwitch(t *testing.T, f *fixture) {
	t.Helper()
	if captures := runsAt(f.runs("T-1"), "capture"); len(captures) != 1 || captures[0].Round != 1 {
		t.Fatal("held submission opened capture before switch", captures)
	}
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx)
	if err == nil && safe {
		f.e.CancelSwitch()
	}
	f.e.UnlockSwitch()
	if err != nil || !safe {
		t.Fatalf("held implementation did not allow a switch: safe=%t err=%v", safe, err)
	}
	designOK(t, f.e.Leave(f.ctx))
	implements := runsAt(f.runs("T-1"), "implement")
	if len(implements) != 2 || implements[1].Round != 2 || implements[1].Status != "interrupted" {
		t.Fatal("switch did not record an interrupted fix round", implements)
	}
	requireText(t, implements[1].Result, `"summary":"Address review"`, `"dispositions":[{"finding":1,"action":"fixed"`)
}

func recordLineageFailure(t *testing.T, f *fixture, a *attemptState, want graph.Failure, stage string) {
	t.Helper()
	err := f.e.roundStages(f.ctx, a)
	if err == nil || failure(err) != want || a.stage != stage {
		t.Fatalf("round %d ended in %s with %v, want %s/%s", a.round, a.stage, err, stage, want)
	}
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
}
