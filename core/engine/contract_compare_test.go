package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseCompareAttemptPinsBaseAndModel(t *testing.T) {
	t.Parallel()
	t.Run("pinned base and model", caseComparePinnedLeaf)
	t.Run("ref-write-fails", caseCompareRefWriteFails)
}

func caseComparePinnedLeaf(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleCaseComparePinnedLeaf) }

func bubbleCaseComparePinnedLeaf(t *testing.T) {
	f := newCompareFixture(t, "T-1")
	base := f.base
	main := f.commit(map[string]string{"main-only.txt": "original answer\n", "theora.gate.json": gateFile(gateArgs("fail"))})
	f.moveMain(main)
	f.provider.set("T-1/arm-a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		run := runsAt(f.runs("T-1"), "implement")[0]
		if req.Model != "arm-a" || run.BaseCommit != base || f.treeHead(run.Worktree) != base {
			t.Error("opening implement lost pin", req.Model, run)
		}
		if _, err := os.Stat(filepath.Join(run.Worktree, "main-only.txt")); !os.IsNotExist(err) {
			t.Error("main answer reached arm", err)
		}
		requireText(t, requestText(req), "base_commit: "+base)
		if err := os.MkdirAll(f.e.attemptOutputs(f.task("T-1"), 1), 0755); err != nil {
			t.Error(err)
		}
		return writeSubmit("t1.txt", "arm answer\n"), nil
	})
	f.done()
	if got := modelsForRun(t, f, runsAt(f.runs("T-1"), "review")[0].ID); !reflect.DeepEqual(got, []string{"reviewer"}) {
		t.Fatal("reviewer model", got)
	}
	if f.provider.count("T-1/implementer") != 0 {
		t.Fatal("used configured implementer")
	}
	checkCompareDone(t, f, "T-1", base, main)
	task := f.task("T-1")
	if retained, err := f.git.CompareRef(f.ctx, task.GoalID, task.ID, ""); err != nil || retained != task.MergedCommit {
		t.Fatal("compare candidate lost after cleanup", retained, task.MergedCommit, err)
	}
}

func caseCompareRefWriteFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubbleCaseCompareRefWriteFails)
}

func bubbleCaseCompareRefWriteFails(t *testing.T) {
	f := newCompareFixture(t, "T-1")
	f.e.deps.Git = compareRefDenied{Git: f.git}

	prepareAttemptChoices(t, f)
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	err := f.e.runAttemptStages(f.ctx, a, true)
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
	if task := f.task("T-1"); task.MergedCommit != "" {
		t.Fatal("unretained candidate completed", task)
	}
	reviews := runsAt(f.runs("T-1"), "review")
	if len(reviews) != 1 || reviews[0].Status != "failed" || !strings.Contains(reviews[0].Result, "compare ref denied") {
		t.Fatal("ref failure was reported as review success", reviews)
	}
}

func caseCompareGrade(t *testing.T) {
	bubble := func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		before := f.commit(map[string]string{"answer.txt": "answer\n"})
		after := f.commit(map[string]string{"answer.txt": "changed\n", "binary-name": "\x00data"})
		if lines, err := f.e.gradeLines(f.ctx, before, after); err != nil || lines != 2 {
			t.Fatal("grade lines must add insertions and deletions, excluding binary", lines, err)
		}
	}
	t.Run("changed-lines", func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	for _, verdict := range []string{"pass", "changes_requested", "minor-in-scope"} {
		bubble := func(t *testing.T) {
			f := newCompareFixture(t, "T-1")
			scopeSQL(t, f, "UPDATE tasks SET checks=? WHERE goal_id=? AND id='T-1'", briefJSON([][]string{gateArgs("pass", "grade-check")}), f.goalID)
			arm := compareArmSetup(t, f)
			meta, err := json.Marshal(arm.compare)
			if err != nil {
				t.Fatal(err)
			}
			scopeSQL(t, f, "UPDATE tasks SET compare=? WHERE goal_id=? AND id='T-1'", string(meta), f.goalID)
			installCompareRoles(t, f, false)
			entered, release := make(chan struct{}), make(chan struct{})
			f.provider.set("T-1/grader", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
				if n > 0 && verdict == "minor-in-scope" {
					requireText(t, producerOutput(req, "submit_review"), "submit_review rejected", "review scope", "blocking", "t1.txt")
					return rejectReview(), nil
				}
				err := checkGradeRequest(t, f, req)
				close(entered)
				if err != nil {
					return codex.Response{}, err
				}
				select {
				case <-release:
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
				if verdict == "pass" {
					return passReview(), nil
				}
				if verdict == "minor-in-scope" {
					return response(toolCall("submit_review", agent.Review{Verdict: "pass", Summary: "Grade follow-up", Prior: []agent.PriorFinding{}, Findings: []agent.Finding{{Severity: "minor", File: "t1.txt", Summary: "Check behavior", Reason: "Needs evidence"}}})), nil
				}
				return rejectReview(), nil
			})
			f.done()
			awaitSignal(t, f.waitCtx, entered)
			before := f.task("T-1")
			if len(f.e.active) != 0 || !f.e.readWorkersActive() || len(f.e.waitingRuns()) != 1 {
				t.Fatal("grade did not use slot-free worker ownership", f.e.waitingRuns())
			}
			f.e.LockSwitch()
			safe, err := f.e.CanSwitch(f.ctx)
			f.e.UnlockSwitch()
			if err != nil || safe {
				t.Fatal("binary switch ignored grade", safe, err)
			}
			close(release)
			f.until(func() bool { return f.e.grade == nil })
			wantVerdict := verdict
			if verdict == "minor-in-scope" {
				wantVerdict = "changes_requested"
				if f.provider.count("T-1/grader") != 2 {
					t.Error("grader did not correct the rejected minor")
				}
			}
			checkGradeResult(t, f, wantVerdict)
			if !reflect.DeepEqual(before, f.task("T-1")) {
				t.Fatal("grade changed arm result", before, f.task("T-1"))
			}
			f.e.reset = false
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			f.tick()
			if len(runsAt(f.runs("T-1"), "grade")) != 1 {
				t.Fatal("successful grade repeated after reset")
			}
		}
		t.Run(verdict, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

func checkGradeRequest(t *testing.T, f *fixture, req codex.Request) error {
	rows, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: f.goalID, ID: "T-1"}, nil)
	runs := runsAt(rows, "grade")
	if err != nil || len(runs) == 0 {
		err := fmt.Errorf("grade run missing: %v", err)
		t.Error(err)
		return err
	}
	run := runs[0]
	task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: f.goalID, ID: "T-1"})
	if err != nil {
		t.Error(err)
		return err
	}
	head, err := f.git.WorktreeHead(f.ctx, run.Worktree)
	if err != nil {
		t.Error(err)
		return err
	}
	if req.Provider != "claude" || head != task.MergedCommit || run.BaseCommit != f.base || run.CandidateCommit != task.MergedCommit {
		t.Error("grade lost fixed model or candidate", req, run, task)
	}
	requireText(t, requestText(req), "Diff: "+f.base+".."+task.MergedCommit, "base_commit: "+f.base)
	reviews := runsAt(rows, "review")
	if len(reviews) == 0 || reviews[len(reviews)-1].Status != "succeeded" || reviews[len(reviews)-1].CandidateCommit != task.MergedCommit {
		err := fmt.Errorf("grade candidate has no successful review: %+v", reviews)
		t.Error(err)
		return err
	}
	lastReview := reviews[len(reviews)-1]
	requireText(t, lastReview.Result, "Arm follow-up")
	_, checks, _ := strings.Cut(requestText(req), "Candidate checks:\n")
	checks, _, _ = strings.Cut(checks, "# Implementer claims")
	requireText(t, checks, `["fixture" "pass" "grade-check"]: exit 0`, fmt.Sprintf(`read_output "gate-%d-1"`, lastReview.ID))
	if strings.Contains(requestText(req), "# Prior findings") || strings.Contains(req.Instructions, "Arm reviewer contract") {
		t.Error("grade inherited arm review history or contract")
	}
	return nil
}

func checkGradeResult(t *testing.T, f *fixture, verdict string) {
	grades := runsAt(f.runs("T-1"), "grade")
	var result gradeResult
	if len(grades) != 1 || grades[0].Status != "succeeded" || json.Unmarshal([]byte(grades[0].Result), &result) != nil || result.Verdict != verdict || result.Lines != 1 || runUsage(t, f, grades[0].ID).Output == 0 {
		t.Fatal("grade result lost", grades, result)
	}
	if verdict == "changes_requested" && (len(result.Findings) != 1 || result.Findings[0].Severity != "blocking" || result.Findings[0].File != "t1.txt") {
		t.Fatal("grade lost corrected blocking finding", result)
	}
}

func compareGradeTask(t *testing.T, f *fixture, mode string) {
	candidate := f.commit(map[string]string{"answer.txt": "answer\n"})
	scopeSQL(t, f, "UPDATE tasks SET status='done',attempt=1,merged_commit=? WHERE goal_id=? AND id='T-1'", candidate, f.goalID)
	if mode != "missing" {
		head := candidate
		if mode == "different" {
			head = f.base
		}
		if _, err := f.git.CompareRef(f.ctx, f.goalID, "T-1", head); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "reset" {
		if _, err := f.db.StartRun(f.ctx, store.Run{GoalID: f.goalID, TaskID: "T-1", Attempt: 1, Round: 1, Stage: "grade", StartedAt: f.clock.Now()}); err != nil {
			t.Fatal(err)
		}
	}
}

func caseCompareGradeFailures(t *testing.T) {
	for _, mode := range []string{"failure", "missing", "different", "auth", "stop", "reset"} {
		bubble := func(t *testing.T) {
			f := newCompareFixture(t, "T-1")
			compareGradeTask(t, f, mode)
			entered := make(chan struct{})
			f.provider.set("T-1/grader", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				switch mode {
				case "auth":
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "grader authentication denied"}
				case "stop":
					close(entered)
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				case "reset":
					return passReview(), nil
				default:
					return codex.Response{}, errors.New("grader failed")
				}
			})
			f.tick()
			if mode == "stop" {
				awaitSignal(t, f.waitCtx, entered)
				if err := f.e.Leave(f.ctx); err != nil {
					t.Fatal(err)
				}
			} else {
				f.until(func() bool { return f.e.grade == nil })
				f.tick()
			}
			grades := runsAt(f.runs("T-1"), "grade")
			want := 1
			switch mode {
			case "failure", "reset":
				want = 2
			}
			if len(grades) != want || f.task("T-1").Status != graph.Done || f.task("T-1").Attempt != 1 {
				t.Fatal("grade failure changed arm or retry count", grades, f.task("T-1"))
			}
			if mode == "stop" && grades[0].Status != "interrupted" || mode == "reset" && (grades[0].Status != "interrupted" || grades[1].Status != "succeeded") {
				t.Fatal("grade interruption was not retriable", grades)
			}
			if mode == "auth" && (!f.e.authPaused || f.e.authRole().Model != "grader") {
				t.Fatal("grade authentication used arm role", f.e.authRole())
			}
		}
		t.Run(mode, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

func caseCompareRoleRuns(t *testing.T) {
	for _, lanes := range []bool{true, false} {
		bubble := func(t *testing.T) {
			f := newCompareFixture(t, "T-1")
			a := compareArmSetup(t, f)
			if !lanes {
				a.compare.Without = append(a.compare.Without, "delegate")
			}
			data, err := json.Marshal(a.compare)
			if err != nil {
				t.Fatal(err)
			}
			scopeSQL(t, f, "UPDATE tasks SET compare=? WHERE goal_id=? AND id='T-1'", string(data), f.goalID)
			spec := f.e.agentSpec(f.ctx, a, "implementer")
			if (spec.Delegate != nil) != lanes {
				t.Fatal("delegate callback does not follow arm", spec.Delegate != nil)
			}
			installCompareRoles(t, f, lanes)
			f.done()
			children := causeChildren(t, f)
			if len(children) != 1 || children[0].Status != "succeeded" {
				t.Fatal("arm cause did not complete", children, f.log.String())
			}
			rows, err := f.db.Runs(f.ctx, lanesRef(), nil)
			if err != nil || len(runsAt(rows, "implement")) != map[bool]int{true: 1, false: 0}[lanes] {
				t.Fatal("arm lane runs", rows, err)
			}
			if f.provider.count("T-1/reviewer") != 0 || f.task("T-1").Attempt != 1 {
				t.Fatal("arm fell back to configured reviewer", f.task("T-1"))
			}
		}
		t.Run(fmt.Sprintf("lanes-%t", lanes), func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

func compareArmSetup(t *testing.T, f *fixture) *attemptState {
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.compare.Reviewer = Role{Provider: "claude", Model: "arm-review", Effort: "high", ServiceTier: "default", ContextTokens: 166667,
		Fallback: []codex.Target{{Provider: "codex", Model: "arm-fallback", ContextTokens: 166667}}}
	a.compare.Without = []string{"search"}
	a.compare.Contracts = strings.Repeat("a", 64)
	root := filepath.Join(".theora", "compare", "contracts", a.compare.Contracts)
	for _, role := range []string{"implementer", "reviewer", "cause"} {
		f.write(filepath.Join(root, "roles", role, "agent.md"), strings.Repeat("Arm "+role+" contract. ", 220))
	}
	f.write(filepath.Join(root, "AGENTS.md"), "ARM HARNESS MUST NOT REACH MODEL")
	f.write(".theora/AGENTS.md", "Project harness remains fixed.")
	f.write(".theora/roles/cause/tools.md", "Use read-only tools and submit_cause.")
	return a
}

func installCompareRoles(t *testing.T, f *fixture, lanes bool) {
	step, reviews := 0, 0
	f.provider.set("T-1/arm-a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkCompareRequest(t, req, "implementer", false)
		if laneRequestIndex(req) > 0 {
			return writeSubmit("left.txt", "lane answer\n"), nil
		}
		step++
		if lanes && step == 1 {
			return response(toolCall("delegate", map[string]any{"lanes": []agent.Lane{{Paths: []string{"left.txt"}, Brief: "Write left"}}})), nil
		}
		initial := 1
		if lanes {
			initial = 3
		}
		if step <= initial {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "fixed\n"}), causeSubmit("fixed")), nil
	})
	f.provider.set("T-1/arm-review", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		role := "reviewer"
		if strings.Contains(req.Items[0].Text, "# Cause check") {
			role = "cause"
		}
		checkCompareRequest(t, req, role, true)
		if req.Provider != "claude" || req.Effort != "high" || req.ServiceTier != "default" || len(req.Fallback) != 1 || req.Fallback[0].Model != "arm-fallback" {
			t.Error("review chain lost arm settings", req)
		}
		if role == "cause" {
			return causeReply(true), nil
		}
		reviews++
		if reviews == 1 {
			return response(toolCall("submit_review", agent.Review{Prior: []agent.PriorFinding{}, Verdict: "changes_requested", Summary: "Fix", Findings: causeFindings()})), nil
		}
		return response(toolCall("submit_review", agent.Review{
			Verdict: "pass", Summary: "Arm passed", Findings: []agent.Finding{{Severity: "minor", File: "followup.txt", Summary: "Arm follow-up", Reason: "Outside arm scope"}},
			Prior: []agent.PriorFinding{{Finding: 1, Resolved: true, Reason: "Verified diff"}, {Finding: 2, Resolved: true, Reason: "Verified diff"}},
		})), nil
	})
}

func checkCompareRequest(t *testing.T, req codex.Request, role string, search bool) {
	requireText(t, req.Instructions, "Arm "+role+" contract.", "Project harness remains fixed.")
	if strings.Contains(req.Instructions, "ARM HARNESS") {
		t.Error("arm changed harness")
	}
	found := false
	for _, tool := range req.Tools {
		found = found || tool.Name == "search"
	}
	if found != search {
		t.Error("arm tool removal crossed role boundary", role, found)
	}
}

func caseCompareAuthModels(t *testing.T) {
	for _, role := range []string{"implementer", "lane", "reviewer", "cause", "implement-finish", "review-finish"} {
		bubble := func(t *testing.T) {
			f := newCompareFixture(t, "T-1")
			a := laneAttempt(t, f)
			a.compare = compareArmSetup(t, f).compare
			model := a.compare.Role
			spec := f.e.agentSpec(f.ctx, a, "implementer")
			switch role {
			case "lane":
				spec = f.e.laneSpec(f.ctx, a, &laneState{index: 1, runID: a.runID}, []agent.Lane{{Paths: []string{"left.txt"}}}, f.e.settings())
			case "reviewer", "review-finish":
				a.stage = "review"
				spec = f.e.agentSpec(f.ctx, a, "reviewer")
				model = a.compare.Reviewer
			case "cause":
				var err error
				spec, err = f.e.causeSpec(f.ctx, a, agent.Submit{}, []int{1}, a.runID, a.base, a.base)
				if err != nil {
					t.Fatal(err)
				}
				model = a.compare.Reviewer
			}
			finish := strings.HasSuffix(role, "-finish")
			f.provider.set("T-1/"+model.Model, func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
				return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "arm authentication denied"}
			})
			_, err := agent.Run(f.ctx, spec)
			if failure(err) != graph.ProviderRejected {
				t.Fatal("script did not reject", err)
			}
			if finish {
				// Isolate the finish path from the request observer's authentication pause.
				f.e.providerMu.Lock()
				f.e.authPaused = false
				f.e.authModel = nil
				delete(f.e.authNotified, a.runID)
				f.e.providerMu.Unlock()
				out := f.e.fail(f.ctx, a, err)
				if out.err != nil {
					t.Fatal(out.err)
				}
			}
			f.e.providerMu.Lock()
			paused, got := f.e.authPaused, f.e.authRole()
			f.e.providerMu.Unlock()
			if !paused || !reflect.DeepEqual(got, model) {
				t.Fatal("authentication pause lost arm chain", paused, got, model)
			}
		}
		t.Run(role, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

func caseCompareMetadataRejected(t *testing.T) {
	t.Parallel()
	texts := []string{"{", "null", "{}"}
	valid := compareMeta{Pair: 1, Base: strings.Repeat("a", 40), Role: Role{Provider: "codex", Model: "arm-a"}, Reviewer: Role{Provider: "codex", Model: "reviewer"}, Grader: Role{Provider: "claude", Model: "grader"}}
	for _, change := range []func(*compareMeta){
		func(m *compareMeta) { m.Base = "bad" },
		func(m *compareMeta) { m.Contracts = "../outside" },
		func(m *compareMeta) { m.Reviewer = Role{} },
		func(m *compareMeta) { m.Grader = Role{} },
	} {
		meta := valid
		change(&meta)
		data, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(data))
	}
	for _, text := range texts {
		bubble := func(t *testing.T) {
			f := newCompareFixture(t, "T-1")
			scopeSQL(t, f, "UPDATE tasks SET compare=? WHERE goal_id=? AND id='T-1'", text, f.goalID)

			prepareAttemptChoices(t, f)
			f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
			a := f.e.newAttempt(f.task("T-1"), nil)
			err := f.e.runAttemptStages(f.ctx, a, true)
			designOK(t, f.e.closeStage(f.ctx, a, err, ""))
			runs := f.runs("T-1")
			if len(runs) != 1 || runs[0].Stage != "prepare" || runs[0].Failure != graph.InternalError || !strings.Contains(runs[0].Result, "compare") {
				t.Fatal("invalid compare not recorded", runs)
			}
			if f.provider.count("T-1/implementer") != 0 || f.provider.count("T-1/reviewer") != 0 {
				t.Fatal("invalid compare reached provider")
			}
		}
		t.Run(text, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

// A comparison stop pauses running arms like any Task stop; a later start continues the same attempt, and the paused Goal can be closed meanwhile.
func caseCompareStopPausesRunningArms(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubbleCaseCompareStopPausesRunningArms)
}

func bubbleCaseCompareStopPausesRunningArms(t *testing.T) {
	f := newCompareFixture(t, "T-1")
	clearSelection(t, f)
	entered := make(chan struct{})
	f.provider.set("T-1/arm-a", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		return writeSubmit("t1.txt", "arm answer\n"), nil
	})
	setCompareStopped(t, f, true)
	setCompareStopped(t, f, false)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	setCompareStopped(t, f, true)
	f.tick()
	f.until(func() bool { return f.task("T-1").Status == graph.Paused })
	before := len(f.runs("T-1"))
	f.tick()
	if f.task("T-1").Status != graph.Paused || len(f.runs("T-1")) != before {
		t.Fatal("stopped comparison kept running", f.task("T-1"), f.runs("T-1"))
	}
	if _, err := f.db.CloseGoal(f.ctx, f.goalID, "paused", "human"); err != nil {
		t.Fatal("paused comparison refused close", err)
	}
	executionSQL(t, f, "UPDATE tasks SET status='paused',blocked_reason=NULL WHERE goal_id=? AND id='T-1'", f.goalID)
	setCompareStopped(t, f, false)
	f.done()
	if task := f.task("T-1"); task.Status != graph.Done || task.Attempt != 1 || len(runsAt(f.runs("T-1"), "prepare")) != 1 {
		t.Fatal("start did not continue the paused attempt", task, f.runs("T-1"))
	}
}

func setCompareStopped(t *testing.T, f *fixture, stopped bool) {
	if _, err := f.db.SetGoalStopped(f.ctx, f.goalID, stopped); err != nil {
		t.Fatal(err)
	}
}

func newCompareFixture(t *testing.T, ids ...string) *fixture {
	f := newFixture(t, nil, nil)
	f.goalID = "G-2"
	for _, id := range ids {
		f.provider.set(id+"/grader", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) { return passReview(), nil })
	}
	var tasks []graph.Task
	for i, id := range ids {
		meta := compareMeta{Source: "G-1/T-1", Pair: i/2 + 1, Base: f.base, Arm: id,
			Role:     Role{Provider: "codex", Model: "arm-a", ContextTokens: 166667},
			Reviewer: Role{Provider: "codex", Model: "reviewer", ContextTokens: 166667},
			Grader:   Role{Provider: "claude", Model: "grader", ContextTokens: 166667}}
		data, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, graph.Task{GoalID: f.goalID, ID: id, Status: graph.Pending, Title: id, Spec: "Implement " + id, Touches: []string{"t1.txt"}, Compare: string(data)})
	}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: f.goalID, Title: "Compare", Spec: "Offline arms", Compare: true}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	setCompareStopped(t, f, false)
	return f
}

func checkCompareDone(t *testing.T, f *fixture, id, base, main string) {
	task := f.task(id)
	runs := f.runs(id)
	reviews := runsAt(runs, "review")
	if task.Status != graph.Done || len(reviews) == 0 || task.MergedCommit != reviews[len(reviews)-1].CandidateCommit || task.MergedCommit == "" {
		t.Fatalf("compare completion: task=%+v runs=%+v", task, runs)
	}
	if len(runsAt(runs, "merge")) != 0 || len(f.calls("PushCommit")) != 0 || f.publishedHead() != main {
		t.Fatal("compare published to main", runs, f.publishedHead())
	}
	for _, run := range runs {
		if run.Stage != "prepare" && run.BaseCommit != base {
			t.Errorf("base moved: %+v", run)
		}
		var value attemptRunResult
		if json.Unmarshal([]byte(normalizeResult(run.Result)), &value) == nil && value.Synced != nil {
			t.Fatal("compare capture synced main", run)
		}
	}
	path, _ := f.e.taskTree(task, task.Attempt)
	for _, name := range []string{path, path + ".owner", f.e.attemptOutputs(task, task.Attempt)} {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			t.Errorf("not collected: %s: %v", name, err)
		}
	}
}

type compareRefDenied struct{ Git }

func (g compareRefDenied) CompareRef(context.Context, string, string, string) (string, error) {
	return "", errors.New("compare ref denied")
}

func (g *fakeGitBound) CompareRef(ctx context.Context, goal, task, commit string) (string, error) {
	err := g.begin(ctx, "CompareRef", goal, task, commit)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	ref := "refs/theora-compare/" + goal + "/" + task
	if !fakeCompareRefName(ref) {
		return "", errors.New("invalid compare ref")
	}
	if commit == "" {
		return g.state.branches[ref], nil
	}
	if _, ok := g.state.commits[commit]; !ok {
		return "", errors.New("unknown compare commit")
	}
	g.state.branches[ref] = commit
	return commit, nil
}

func (g *fakeGitBound) localGradeStat(revisions string) (string, error) {
	base, head, ok := strings.Cut(revisions, "..")
	before, hasBase := g.state.commits[base]
	after, hasHead := g.state.commits[head]
	if !ok || !hasBase || !hasHead {
		return "", errors.New("invalid numstat revisions")
	}
	var stat strings.Builder
	for _, name := range fakeChanges(before.files, after.files) {
		left, right := string(before.files[name]), string(after.files[name])
		if strings.ContainsRune(left+right, '\x00') {
			fmt.Fprintf(&stat, "-\t-\t%s\x00", name)
			continue
		}
		added, deleted := fakeLineCounts(left, right)
		fmt.Fprintf(&stat, "%d\t%d\t%s\x00", added, deleted, name)
	}
	return stat.String(), nil
}

func fakeLineCounts(left, right string) (int, int) {
	lines := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	a, b := lines(left), lines(right)
	lengths := make([]int, len(b)+1)
	for _, line := range a {
		previous := 0
		for j, other := range b {
			next := lengths[j+1]
			if line == other {
				lengths[j+1] = previous + 1
			} else {
				lengths[j+1] = max(lengths[j], lengths[j+1])
			}
			previous = next
		}
	}
	return len(b) - lengths[len(b)], len(a) - lengths[len(b)]
}

func fakeCompareRefName(ref string) bool {
	if strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.HasSuffix(ref, ".") {
		return false
	}
	for _, c := range ref {
		if c <= ' ' || c == 127 || strings.ContainsRune("~^:?*[\\", c) {
			return false
		}
	}
	for _, part := range strings.Split(ref, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
