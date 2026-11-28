package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkReusedExecutionSource(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	source := strings.Repeat("provider", 11000)
	checkReusedConversationPairs(t, source)
	tree, _, err := f.git.SubmitTree(f.ctx, a.worktree, a.base)
	designOK(t, err)
	first := seedCheckRecord(t, f, a.runID, source, agent.RunCheck{CallID: "run_first", Argv: []string{"node", "first"}, StartTree: tree, EndTree: tree}, "FIRST DB")
	second := ""
	joins := 0
	spec.Join = func(context.Context) (string, error) {
		joins++
		if joins == 1 {
			return "joined", nil
		}
		return "", nil
	}
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("submit", agent.Submit{Summary: "join", TestsRun: []string{first}})), nil
		}
		if n != 1 || req.Items[len(req.Items)-1].Output != "joined" {
			return codex.Response{}, fmt.Errorf("intermediate citation not accepted")
		}
		var err error
		second, err = appendCheckRecord(f, a.runID, source, agent.RunCheck{CallID: "run_second", Argv: []string{"node", "second"}, StartTree: tree, EndTree: tree}, "SECOND DB")
		if err != nil {
			return codex.Response{}, err
		}
		if err := appendGenericOutput(f, a.runID, source, "WRONG PROVIDER RESULT"); err != nil {
			return codex.Response{}, err
		}
		if err := appendGenericOutput(f, a.runID, "run_first", "WRONG GENERAL RESULT"); err != nil {
			return codex.Response{}, err
		}
		return response(toolCall("submit", agent.Submit{Summary: "done", TestsRun: []string{}})), nil
	})
	result, err := agent.Run(f.ctx, spec)
	designOK(t, err)
	if result.Submit == nil || second == "" {
		t.Fatal("same-run reuse not exercised")
	}
	for _, query := range [][2]string{{first, "FIRST DB"}, {second, "SECOND DB"}} {
		output, err := spec.ReadOutput(query[0])
		designOK(t, err)
		if output != query[1] {
			t.Fatalf("identified result row replaced: %q", output)
		}
	}
	designOK(t, agent.WriteRunOutput(spec.RunOutputDir, "run_first", "FIRST FULL"))
	designOK(t, agent.WriteRunOutput(spec.RunOutputDir, "run_second", "SECOND FULL"))
	for _, query := range [][2]string{{first, "FIRST FULL"}, {second, "SECOND FULL"}} {
		output, err := spec.ReadOutput(query[0])
		designOK(t, err)
		if output != query[1] {
			t.Fatal("execution file replaced", output)
		}
	}
	designOK(t, f.e.finishImplement(f.ctx, a, result, nil))
	designOK(t, os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("done\n"), 0600))
	designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
	designOK(t, f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureCandidate(f.ctx, a) }))
	designOK(t, f.e.reviewPacket(f.ctx, a))
	original := a.packet.ImplementerChecks
	requireText(t, original, first, `["node","first"]`)
	if strings.Contains(original, second) || strings.Contains(original, `["node","second"]`) {
		t.Fatal("uncited execution became evidence", original)
	}
	f.e = New(f.deps)
	resumed, err := f.e.resume(f.ctx, f.task("T-1"))
	designOK(t, err)
	if resumed == nil {
		t.Fatal("resume missing")
	}
	designOK(t, f.e.stage(f.ctx, resumed, "capture", func() error { return f.e.captureCandidate(f.ctx, resumed) }))
	designOK(t, f.e.reviewPacket(f.ctx, resumed))
	if resumed.packet.ImplementerChecks != original {
		t.Fatal("restart reassigned the citation", resumed.packet.ImplementerChecks)
	}
}

func checkReusedConversationPairs(t *testing.T, id string) {
	t.Helper()
	items := []codex.Item{{Kind: "message", Role: "user", Text: "packet"},
		{Kind: "function_call", CallID: id, Name: "run"}, {Kind: "function_call_output", CallID: id, Output: "first"},
		{Kind: "function_call", CallID: id, Name: "read_file"}, {Kind: "function_call_output", CallID: id, Output: "second"},
		{Kind: "function_call", CallID: id, Name: "delete_file"}}
	restored := answeredConversationItems(items)
	if len(restored) != 5 || restored[2].Name != "run" || restored[4].Name != "read_file" {
		t.Fatal("reused ID reassigned conversation pairs")
	}
}

func checkReviewDiffBudget(t *testing.T) {
	for _, historical := range []bool{false, true} {
		t.Run(fmt.Sprint(historical), parallelFixtureBubble(func(t *testing.T) { checkReviewDiffBudgetCase(t, historical) }))
	}
}

func checkReviewDiffBudgetCase(t *testing.T, historical bool) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	designOK(t, os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("old\n"), 0600))
	old, _, err := f.git.SubmitTree(f.ctx, a.worktree, a.base)
	designOK(t, err)
	designOK(t, os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("new\n"), 0600))
	candidate := f.captureTree(a.worktree)
	current, err := f.git.TaskCommitTree(f.ctx, candidate)
	designOK(t, err)
	var refs []string
	for i := range 8 {
		start := current
		if historical && i >= 4 {
			start = old
		}
		refs = append(refs, seedCheckRecord(t, f, a.runID, fmt.Sprintf("provider-%d", i), agent.RunCheck{CallID: fmt.Sprintf("execution-%d", i), Argv: []string{"node", fmt.Sprint(i)}, StartTree: start, EndTree: current}, "checked"))
	}
	a.submit = &agent.Submit{Summary: "checked", TestsRun: refs}
	a.result = a.submit
	designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
	designOK(t, f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureCandidate(f.ctx, a) }))
	assertReviewDiffCount(t, f, a, historical)
	original := a.packet.ImplementerChecks
	f.e = New(f.deps)
	resumed, err := f.e.resume(f.ctx, f.task("T-1"))
	designOK(t, err)
	if resumed == nil {
		t.Fatal("resume missing")
	}
	designOK(t, f.e.stage(f.ctx, resumed, "capture", func() error { return f.e.captureCandidate(f.ctx, resumed) }))
	assertReviewDiffCount(t, f, resumed, historical)
	if original != resumed.packet.ImplementerChecks {
		t.Fatal("restart changed the check projection")
	}
}

func assertReviewDiffCount(t *testing.T, f *fixture, a *attemptState, historical bool) {
	t.Helper()
	before := len(f.calls("ChangedFiles"))
	designOK(t, f.e.reviewPacket(f.ctx, a))
	want := 1 // The review's base..candidate scope query is independent of check evidence.
	if historical {
		want++
	}
	if got := len(f.calls("ChangedFiles")) - before; got != want {
		t.Fatalf("review diff calls=%d want=%d", got, want)
	}
	if strings.Count(a.packet.ImplementerChecks, " · r1 · ") != 8 || strings.Contains(a.packet.ImplementerChecks, "참조를 풀 수 없음") {
		t.Fatal("diff budget did not cover eight valid executions", a.packet.ImplementerChecks)
	}
}

func checkCauseLiteralOutput(t *testing.T) {
	f := newCauseFixture(t)
	a := laneAttempt(t, f)
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: a.runID, Stage: "review", Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
	designOK(t, err)
	tree, _, err := f.git.SubmitTree(f.ctx, a.worktree, a.base)
	designOK(t, err)
	spec, err := f.e.causeSpec(f.ctx, a, agent.Submit{}, []int{1}, id, a.base, tree)
	designOK(t, err)
	seedGenericOutput(t, f, a.runID, "output:note", "PARENT PRIVATE")
	seedGenericOutput(t, f, a.runID, "parent-private", "PARENT PRIVATE")
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			item := toolCall("read_file", map[string]any{"path": "base.txt"})
			item.CallID = "output:note"
			return response(item), nil
		case 1:
			return response(toolCall("read_output", map[string]any{"call_id": agent.OutputReference("output:note")})), nil
		case 2:
			output := req.Items[len(req.Items)-1].Output
			if !strings.Contains(output, "2: 1: base") || strings.Contains(output, "PARENT PRIVATE") {
				return codex.Response{}, fmt.Errorf("cause literal output failed: %s", output)
			}
			return response(toolCall("read_output", map[string]any{"call_id": fmt.Sprintf("gate-%d-1", a.runID)}), toolCall("read_output", map[string]any{"call_id": "parent-private"})), nil
		case 3:
			for _, item := range req.Items[len(req.Items)-2:] {
				if !strings.HasPrefix(item.Output, "tool_error:") || strings.Contains(item.Output, "PARENT PRIVATE") {
					return codex.Response{}, fmt.Errorf("cause escaped its output scope: %s", item.Output)
				}
			}
			return causeReply(true), nil
		}
		return codex.Response{}, fmt.Errorf("unexpected cause turn")
	})
	result, err := agent.Run(f.ctx, spec)
	designOK(t, err)
	if result.Cause == nil || !result.Cause.Prior[0].Resolved {
		t.Fatal("cause output sequence incomplete")
	}
}
