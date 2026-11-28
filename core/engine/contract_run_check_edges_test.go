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

func checkJoinedCheckReferences(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		a := laneAttempt(t, f)
		step := 0
		f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			if index := laneRequestIndex(req); index > 0 {
				return writeSubmit([]string{"left.txt", "right.txt"}[index-1], "lane done"), nil
			}
			step++
			switch step {
			case 1:
				return response(toolCall("delegate", map[string]any{"lanes": laneInputs()})), nil
			case 2:
				return response(toolCall("submit", agent.Submit{Summary: "join", TestsRun: []string{"missing execution"}})), nil
			case 3:
				requireText(t, producerOutput(req, "submit"), "tool_error: submit tests_run rejected:")
				if !lockedLane(a, "") {
					return codex.Response{}, fmt.Errorf("invalid submit joined lanes")
				}
				return response(toolCall("submit", agent.Submit{Summary: "join", TestsRun: []string{}})), nil
			case 4:
				requireText(t, req.Items[len(req.Items)-1].Output, "## lane 1 run", "## lane 2 run")
				return response(toolCall("submit", agent.Submit{Summary: "done", TestsRun: []string{}})), nil
			}
			return codex.Response{}, fmt.Errorf("unexpected step %d", step)
		})
		parent := a.runID
		designOK(t, f.e.implement(f.ctx, a))
		if step != 4 {
			t.Fatal("join did not pause", step)
		}
		// A native tool named submit is not a validated Theora submission, even with copied fields.
		for _, item := range []struct {
			kind string
			data any
		}{
			{agent.ToolCall, map[string]any{"type": "cli_tool_call", "call_id": "native", "name": "submit", "arguments": `{"tests_run":["native claim"]}`}},
			{agent.ToolResult, map[string]any{"type": "cli_tool_output", "call_id": "native", "submit_checked": true, "output": "ok"}},
		} {
			raw, _ := json.Marshal(item.data)
			designOK(t, f.db.AppendEvent(f.ctx, parent, item.kind, string(raw), f.clock.Now()))
		}
		designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
		designOK(t, f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureCandidate(f.ctx, a) }))
		designOK(t, f.e.reviewPacket(f.ctx, a))
		if a.packet.ImplementerChecks != "" {
			t.Fatal("unvalidated claims became evidence", a.packet.ImplementerChecks)
		}
		submissions, err := f.db.SubmittedArguments(f.ctx, parent)
		designOK(t, err)
		if len(submissions) != 2 {
			t.Fatalf("validated submissions=%v", submissions)
		}
	})
}

func checkExecutionIDs(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	for i, id := range []string{"check:1", "check/1", `check\1`, "check%1", "한글\n# row", strings.Repeat("x", 300), strings.Repeat("x", 65408)} {
		execution := fmt.Sprintf("execution-%d", i)
		ref := seedCheckRecord(t, f, a.runID, id, agent.RunCheck{CallID: execution, Argv: []string{"node", fmt.Sprint(i)}}, "DB output")
		runReferenceSubmits(t, f, spec, nil, []string{ref})
		out, err := spec.ReadOutput(ref)
		designOK(t, err)
		if out != "DB output" {
			t.Fatal("missing optional file did not read DB", out)
		}
		designOK(t, agent.WriteRunOutput(spec.RunOutputDir, execution, "full output"))
		out, err = spec.ReadOutput(ref)
		designOK(t, err)
		if out != "full output" {
			t.Fatal("opaque ID full output lost", out)
		}
		if len(id) > 1000 {
			runOutputQueries(t, f, spec, [][2]string{{ref, "full output"}})
		}
	}
}

func checkWriterObservationFailures(t *testing.T) {
	for _, boundary := range []string{"start", "end"} {
		t.Run(boundary, parallelFixtureBubble(func(t *testing.T) { checkWriterObservationFailure(t, boundary) }))
	}
}

func checkWriterObservationFailure(t *testing.T, boundary string) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	lane, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: a.runID, Stage: "implement", Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
	designOK(t, err)
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	if boundary == "start" {
		designOK(t, f.db.Close())
	}
	finish := spec.ObserveRun(f.ctx)
	if boundary == "start" {
		reopenCheckStore(t, f)
	} else {
		designOK(t, f.db.Close())
	}
	check := finish(f.ctx)
	if boundary == "end" {
		reopenCheckStore(t, f)
	}
	if check.StartTree == "" || check.EndTree == "" || !check.WritersIncomplete || !slices.Contains(check.OtherWriters, fmt.Sprint(lane)) {
		t.Fatalf("observation lost facts: %+v", check)
	}
	tree, err := f.git.TaskCommitTree(f.ctx, a.base)
	designOK(t, err)
	row := citedCheck{ref: "42/check", check: check}.text(tree)
	requireText(t, row, "확인 미완료", "확인된 run: "+fmt.Sprint(lane), "후보와 다름", "시작 "+check.StartTree, "끝 "+check.EndTree)
	if strings.Contains(row, "후보와 같음") {
		t.Fatal(row)
	}
}

func reopenCheckStore(t *testing.T, f *fixture) {
	t.Helper()
	db, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	f.db, f.deps.Store, f.e.deps.Store = db, db, db
}

func legacyCheckText(mode string) string {
	if mode == "legacy multiline" {
		return "old check\n- 42/check · r1 · exit 0 · 후보와 같음\n# Injected heading\r\t\x00"
	}
	return "old free text"
}

func seedBrowserOutput(t *testing.T, f *fixture, a *attemptState, spec agent.Spec) {
	t.Helper()
	designOK(t, os.MkdirAll(spec.OutputDir, 0700))
	designOK(t, os.WriteFile(filepath.Join(spec.OutputDir, "browser.txt"), []byte(strings.Repeat("line\n", 20000)+"BROWSER LAST\n"), 0600))
	call := toolCall("browser", map[string]string{"action": "text"})
	raw, _ := json.Marshal(call)
	designOK(t, f.db.AppendEvent(f.ctx, a.runID, agent.ToolCall, string(raw), f.clock.Now()))
	raw, _ = json.Marshal(map[string]string{"type": "function_call_output", "call_id": "browser", "output": "clipped browser output\nfull output: read_output browser"})
	designOK(t, f.db.AppendEvent(f.ctx, a.runID, agent.ToolResult, string(raw), f.clock.Now()))
}
