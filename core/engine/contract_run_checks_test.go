package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// Fixture records exercise the consumer independently of command launching (owned by agent tests).
func seedCheckRecord(t *testing.T, f *fixture, run int64, call string, check agent.RunCheck, output string) string {
	t.Helper()
	reference, err := appendCheckRecord(f, run, call, check, output)
	designOK(t, err)
	return reference
}

func appendCheckRecord(f *fixture, run int64, call string, check agent.RunCheck, output string) (string, error) {
	if check.CallID == "" {
		check.CallID = call
	}
	for _, event := range []struct {
		kind  string
		value any
	}{
		{agent.ToolCall, func() codex.Item {
			item := toolCall("run", map[string]any{"argv": check.Argv})
			item.CallID = call
			return item
		}()},
		{agent.ToolResult, map[string]any{"type": "function_call_output", "call_id": call, "output": output, "run_check": check}},
	} {
		data, err := json.Marshal(event.value)
		if err != nil {
			return "", err
		}
		if err := f.db.AppendEvent(f.ctx, run, event.kind, string(data), f.clock.Now()); err != nil {
			return "", err
		}
	}
	return agent.RunReference(fmt.Sprint(run), check.CallID), nil
}

func checkReviewExecutionEvidence(t *testing.T) {
	for _, mode := range []string{"later edit", "rerun", "command changes files", "missing tree", "legacy citation", "legacy multiline", "browser output"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkReviewExecutionCase(t, mode) }))
	}
}

func checkReviewExecutionCase(t *testing.T, mode string) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	ref, check := seedCheckedSubmission(t, f, a, mode)
	a.round = 2
	designOK(t, f.e.openStage(f.ctx, a, "implement"))
	designOK(t, os.WriteFile(filepath.Join(a.worktree, "later.txt"), []byte("later\n"), 0600))
	refs := []string{}
	if mode == "rerun" {
		finish := f.e.agentSpec(f.ctx, a, "implementer").ObserveRun(f.ctx)
		check = finish(f.ctx)
		check.Argv, check.ExitCode = []string{"node", "verify.mjs", "{tmp}"}, 0
		refs = []string{seedCheckRecord(t, f, a.runID, "check", check, "r2 output")}
		dir := f.e.runOutputs(a.task, a.runID)
		designOK(t, agent.WriteRunOutput(dir, "check", "r2 full output"))
	}
	reading := false
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if mode == "browser output" {
			if !reading {
				reading = true
				return response(toolCall("read_output", map[string]any{"call_id": "browser", "offset": 20000, "limit": 10})), nil
			}
			requireText(t, producerOutput(req, "read_output"), "BROWSER LAST")
		}
		return response(toolCall("submit", agent.Submit{Summary: "second", TestsRun: refs})), nil
	})
	designOK(t, f.e.implement(f.ctx, a))
	designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
	designOK(t, f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureCandidate(f.ctx, a) }))
	designOK(t, f.e.reviewPacket(f.ctx, a))
	text := a.packet.ImplementerChecks
	if strings.HasPrefix(mode, "legacy") {
		requireText(t, text, fmt.Sprintf("참조를 풀 수 없음: %q", legacyCheckText(mode)))
		if strings.Count(text, "\n") != 1 {
			t.Fatal("unresolved citation escaped its data row", text)
		}
	} else {
		requireText(t, text, `["node","verify.mjs","{tmp}"]`, "시작 "+check.StartTree, "끝 "+check.EndTree)
		if mode == "rerun" {
			requireText(t, text, refs[0], "· r2 ·", "exit 0", "후보와 같음")
			if strings.Contains(text, ref) {
				t.Fatal("older argv execution retained", text)
			}
		} else {
			requireText(t, text, ref, "· r1 ·", "exit 7", "후보와 다름")
		}
	}
	if mode == "later edit" {
		requireText(t, text, "이 실행 뒤 바뀐 파일", "later.txt")
	}
	if !strings.HasPrefix(mode, "legacy") {
		assertCheckDiffBases(t, f, a, check)
	}
	// The same durable rows feed a new engine's resume and review packet.
	f.e = New(f.deps)
	resumed, err := f.e.resume(f.ctx, f.task("T-1"))
	designOK(t, err)
	if resumed == nil {
		t.Fatal("resume missing")
	}
	designOK(t, f.e.stage(f.ctx, resumed, "capture", func() error { return f.e.captureCandidate(f.ctx, resumed) }))
	designOK(t, f.e.reviewPacket(f.ctx, resumed))
	if resumed.packet.ImplementerChecks != text {
		t.Fatalf("restart changed checks:\n%s\n%s", text, resumed.packet.ImplementerChecks)
	}
	if !strings.HasPrefix(mode, "legacy") {
		out, err := f.e.agentSpec(f.ctx, resumed, "reviewer").ReadOutput(ref)
		designOK(t, err)
		if out != "r1 full command output" {
			t.Fatal(out)
		}
	}
}

func seedCheckedSubmission(t *testing.T, f *fixture, a *attemptState, mode string) (string, agent.RunCheck) {
	t.Helper()
	if mode == "missing tree" {
		f.e.deps.Git = runTreeFailure{f.git}
	}
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	finish := spec.ObserveRun(f.ctx)
	if mode == "command changes files" {
		designOK(t, os.WriteFile(filepath.Join(a.worktree, "during.txt"), []byte("during\n"), 0600))
	}
	check := finish(f.ctx)
	check.Argv, check.ExitCode = []string{"node", "verify.mjs", "{tmp}"}, 7
	if mode == "command changes files" && (check.StartTree == "" || check.StartTree == check.EndTree) {
		t.Fatal("command mutation lost", check)
	}
	if mode == "missing tree" {
		if check.StartTree != "" || check.EndTree != "" {
			t.Fatal("failed tree was retained", check)
		}
		f.e.deps.Git = f.git
	}
	ref := seedCheckRecord(t, f, a.runID, "check", check, "r1 clipped output")
	designOK(t, agent.WriteRunOutput(spec.RunOutputDir, "check", "r1 full command output"))
	if strings.HasPrefix(mode, "legacy") {
		ref = legacyCheckText(mode)
	}
	if mode == "browser output" {
		seedBrowserOutput(t, f, a, spec)
	}
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "first\n"}), toolCall("submit", agent.Submit{Summary: "first", TestsRun: []string{ref}})), nil
	})
	if strings.HasPrefix(mode, "legacy") {
		// A stored submit is restored unchanged, not resubmitted through current validation.
		a.submit = &agent.Submit{Summary: "first", TestsRun: []string{ref}}
		a.result = a.submit
		designOK(t, os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("first\n"), 0600))
	} else {
		designOK(t, f.e.implement(f.ctx, a))
	}
	designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
	designOK(t, f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureCandidate(f.ctx, a) }))
	return ref, check
}

type runTreeFailure struct{ Git }

func (g runTreeFailure) SubmitTree(context.Context, string, string) (string, []string, error) {
	return "untrusted tree", nil, fmt.Errorf("snapshot unavailable")
}

func assertCheckDiffBases(t *testing.T, f *fixture, a *attemptState, check agent.RunCheck) {
	t.Helper()
	spec := f.e.agentSpec(f.ctx, a, "reviewer")
	for _, base := range []string{check.StartTree, check.EndTree} {
		if base == "" {
			continue
		}
		if !slices.Contains(spec.DiffBases, base) {
			t.Fatalf("missing diff base %s: %v", base, spec.DiffBases)
		}
		_, err := f.git.ChangedFiles(f.ctx, base, a.candidate)
		designOK(t, err)
	}
}

func checkLaneExecutionReferences(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		a := laneAttempt(t, f)
		designOK(t, os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("parent\n"), 0600))
		parentSpec := f.e.agentSpec(f.ctx, a, "implementer")
		before := parentSpec.ObserveRun(f.ctx)
		var ids []int64
		for range 2 {
			id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: a.runID, Stage: "implement", Attempt: 1, Round: 1, StartedAt: f.clock.Now(), Worktree: a.worktree})
			designOK(t, err)
			ids = append(ids, id)
		}
		// Even a lane closed before command completion was another possible writer.
		designOK(t, f.db.FinishRun(f.ctx, ids[1], "succeeded", "", `{"summary":"lane done","tests_run":[]}`, f.clock.Now()))
		observation := before(f.ctx)
		if !slices.Equal(observation.OtherWriters, []string{fmt.Sprint(ids[0]), fmt.Sprint(ids[1])}) {
			t.Fatalf("writers=%v", observation.OtherWriters)
		}
		observation.Argv = []string{"node", "parent.mjs"}
		parentRef := seedCheckRecord(t, f, a.runID, "check", observation, "parent output")
		var refs []string
		for i, id := range ids {
			lane := &laneState{index: i + 1, runID: id, paths: []string{fmt.Sprintf("lane%d.txt", i)}}
			spec := f.e.laneSpec(f.ctx, a, lane, []agent.Lane{{Paths: []string{"lane0.txt"}}, {Paths: []string{"lane1.txt"}}}, f.e.attemptSettings(f.ctx, a))
			finish := spec.ObserveRun(f.ctx)
			check := finish(f.ctx)
			if !slices.Contains(check.OtherWriters, fmt.Sprint(a.runID)) {
				t.Fatal("lane omitted parent", check)
			}
			check.Argv = []string{"node", fmt.Sprintf("lane%d.mjs", i)}
			ref := seedCheckRecord(t, f, id, "same-call", check, fmt.Sprintf("lane %d output", i))
			refs = append(refs, ref)
			runReferenceSubmits(t, f, spec, []string{parentRef}, []string{ref})
		}
		runReferenceSubmits(t, f, parentSpec, nil, refs)
		runReferenceSubmits(t, f, f.e.laneSpec(f.ctx, a, &laneState{index: 1, runID: ids[0], paths: []string{"left.txt"}}, laneInputs(), f.e.attemptSettings(f.ctx, a)), []string{refs[1]}, []string{refs[0]})
		checkForeignReferences(t, f, a, parentSpec)
		checkLaneOutput(t, f, a, refs, ids)
		a.submit = &agent.Submit{Summary: "parent", TestsRun: append(refs, parentRef)}
		a.candidate = f.captureTree(a.worktree)
		tree, err := f.git.TaskCommitTree(f.ctx, a.candidate)
		designOK(t, err)
		if observation.StartTree != tree || observation.EndTree != tree {
			t.Fatal("writer test did not keep the candidate tree", observation, tree)
		}
		designOK(t, f.e.reviewPacket(f.ctx, a))
		requireText(t, a.packet.ImplementerChecks, "다른 쓰기 run "+fmt.Sprint(ids[0])+", "+fmt.Sprint(ids[1]), "후보와 다름", refs[0], refs[1])
		if strings.Contains(a.packet.ImplementerChecks, "참조를 풀 수 없음") {
			t.Fatal("rejected reference leaked into evidence", a.packet.ImplementerChecks)
		}
	})
}

func checkForeignReferences(t *testing.T, f *fixture, a *attemptState, spec agent.Spec) {
	t.Helper()
	var invalid []string
	for _, run := range []store.Run{
		{GoalID: a.task.GoalID, TaskID: a.task.ID, Attempt: 2, Stage: "implement", Round: 1, StartedAt: f.clock.Now()},
		{GoalID: store.LanesGoal, TaskID: store.LanesTask, Attempt: 1, Stage: "implement", Round: 1, StartedAt: f.clock.Now()},
	} {
		id, err := f.db.StartRun(f.ctx, run)
		designOK(t, err)
		ref := seedCheckRecord(t, f, id, "check", agent.RunCheck{Argv: []string{"node", "foreign.mjs"}}, "foreign")
		invalid = append(invalid, ref)
	}
	invalid = append(invalid, "not a reference", "999999/missing", fmt.Sprint(a.runID)+"/submit", fmt.Sprint(a.runID)+"/unknown")
	runReferenceSubmits(t, f, spec, invalid, []string{})
}

func runReferenceSubmits(t *testing.T, f *fixture, spec agent.Spec, invalid, valid []string) {
	t.Helper()
	step := 0
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if step > 0 {
			out := req.Items[len(req.Items)-1].Output
			if !strings.HasPrefix(out, "tool_error: submit tests_run rejected:") {
				return codex.Response{}, fmt.Errorf("reference rejection missing: %s", out)
			}
		}
		refs := valid
		if step < len(invalid) {
			refs = []string{invalid[step]}
		}
		step++
		return response(toolCall("submit", agent.Submit{Summary: "reference validation", TestsRun: refs})), nil
	})
	result, err := agent.Run(f.ctx, spec)
	designOK(t, err)
	if step != len(invalid)+1 || result.Submit == nil || !slices.Equal(result.Submit.TestsRun, valid) {
		t.Fatalf("submissions=%d result=%+v", step, result)
	}
}

func checkLaneOutput(t *testing.T, f *fixture, a *attemptState, refs []string, ids []int64) {
	t.Helper()
	spec := f.e.agentSpec(f.ctx, a, "reviewer")
	for i, ref := range refs {
		out, err := spec.ReadOutput(ref)
		designOK(t, err)
		if out != fmt.Sprintf("lane %d output", i) {
			t.Fatal("output crossed lane", out)
		}
	}
	dir := f.e.runOutputs(a.task, ids[0])
	designOK(t, agent.WriteRunOutput(dir, "same-call", "untruncated lane output"))
	out, err := spec.ReadOutput(refs[0])
	designOK(t, err)
	if out != "untruncated lane output" {
		t.Fatal("full output not preferred", out)
	}
}
