package taskloop_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func finding(number, prior int) map[string]any {
	f := map[string]any{"number": number, "location": "result", "observation": "read result: unfinished", "expected": "ready"}
	if prior > 0 {
		f["reraises"] = prior
	}
	return f
}

func handled(number int, action, cause string) map[string]any {
	return map[string]any{"number": number, "action": action, "reason": "checked the output", "cause": cause}
}

func submit(rows ...map[string]any) codex.Item {
	return tool("report", map[string]any{"status": "done", "summary": "handled", "dispositions": rows})
}

func findings(rows ...map[string]any) codex.Item {
	return tool("report", map[string]any{"findings": rows})
}

func causeReport(number int, closed bool, reason string) codex.Item {
	return tool("report", map[string]any{"checks": []map[string]any{{"number": number, "closed": closed, "reason": reason}}})
}

func TestPieceReviewContinuesUntilClosed(t *testing.T) {
	t.Parallel()
	g, o, impl := fixture(t, testdir.New(t))
	wait := call("wait", "piece", "p1")
	review := call("review", "piece", "p1", "focus", "verify the output")
	next := reply(review, wait)
	coord := &script{turns: []codex.Response{reply(spawn("write result"), wait), next, next, next, reply(propose())}}
	o.Orchestrator = coord
	jury := &script{turns: []codex.Response{
		reply(causeReport(7, true, "wrong report for a review")),
		reply(findings(finding(7, 0), finding(9, 0))),
		reply(reviewPass()),
		reply(causeReport(7, false, "sibling still writes unfinished")), reply(causeReport(7, true, "both writers inspected")),
		reply(findings(finding(4, 7))),
		reply(causeReport(4, true, "both writers inspected")),
		reply(findings(finding(8, 4))),
		reply(reviewPass()),
	}}
	o.Reviewer = jury
	const cause = "output default in both writers; traced both callers and fixed their shared default"
	impl.turns = []codex.Response{
		reply(write("notes", "private initial tool payload")),
		reply(write("result", "first"), report("done", "initial")),
		reply(submit(handled(7, "fixed", ""), handled(9, "rejected", ""))),
		reply(submit(handled(7, "fixed", cause))),
		reply(write("result", "second"), submit(handled(7, "fixed", cause), handled(9, "rejected", ""))),
		reply(write("sibling", "adjusted"), submit(handled(7, "fixed", "adjusted the shared default too"))),
		reply(submit(handled(4, "fixed", cause))),
		reply(write("result", "ready"), submit(handled(8, "rejected", ""))),
	}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatal(res, err)
	}
	req := impl.requests
	if len(req) != 8 || len(jury.requests) != 9 || len(coord.requests) != 5 {
		t.Fatal(len(req), len(jury.requests), len(coord.requests))
	}
	checkUsageNotice(t, coord.requests, impl.requests, jury.requests)
	checkReviewContinuation(t, req[:6])
	checkReplacement(t, req[6], req[0].RunID, "adjusted the shared default too")
	if req[7].RunID != req[6].RunID {
		t.Fatal("replaced the new implementer after one attempt")
	}
	for i := 1; i <= 3; i++ {
		expectOutput(t, coord.requests[i+1], "review", `"piece":"p1"`, `"status":"running"`)
		expectOutput(t, coord.requests[i+1], "wait", `"piece":"p1"`, `"status":"done"`)
		if coord.requests[i+1].RunID != coord.requests[0].RunID {
			t.Fatal("coordinator replaced")
		}
	}
	expectOutput(t, jury.requests[1], "report", "error:")
	expectOutput(t, jury.requests[3], "report", "error:")
	if got := jury.requests[5].Items[len(jury.requests[5].Items)-1].Text; !strings.Contains(got, "sibling still writes unfinished") || !strings.Contains(got, "adjusted the shared default too") || !strings.Contains(got, "+private initial tool payload") {
		t.Fatal("review missing prior handling or full piece diff", got)
	}
	if got := git(t, g.Repo, "show", res.Commit+":result"); got != "ready" {
		t.Fatal(got)
	}
}

// A returning reviewer must see its previous report call as model history.
func checkPreviousReport(t *testing.T, previous, next codex.Request, report codex.Item) {
	t.Helper()
	if previous.RunID == "" || next.RunID != previous.RunID {
		t.Fatalf("reviewer switched sessions: %s -> %s", previous.RunID, next.RunID)
	}
	for _, item := range next.Items {
		if item.Kind == "function_call" && item.Name == "report" && item.Arguments == report.Arguments {
			return
		}
	}
	t.Fatalf("previous report missing from reviewer history: %s", report.Arguments)
}

func checkReplacement(t *testing.T, req codex.Request, oldID, cause string) {
	t.Helper()
	if req.RunID == oldID {
		t.Fatal("repeated finding resumed old session")
	}
	for _, i := range req.Items {
		if i.Kind == "function_call" || i.Kind == "function_call_output" {
			t.Fatal("old tool history in fresh session")
		}
	}
	msg := messages(req)
	for _, s := range []string{"# 앞 시도 요약", "# 지적 (리뷰 3)", cause, "both writers inspected", "바뀐 파일 요약"} {
		if !strings.Contains(msg, s) {
			t.Fatalf("missing %q in fresh session: %s", s, msg)
		}
	}
	if strings.Contains(msg, "private initial tool payload") {
		t.Fatal("old full conversation leaked into handoff")
	}
}

func TestRestartDuringCauseReply(t *testing.T) {
	t.Parallel()
	t.Run("while implementer receives the cause notice", restartAfterCauseNotice)
	t.Run("after reviewer reports before piece update", restartAfterCauseReport)
}

func restartAfterCauseNotice(t *testing.T) {
	t.Parallel()
	g, o, impl := fixture(t, testdir.New(t))
	wait := call("wait", "piece", "p1")
	o.Orchestrator = &script{turns: []codex.Response{
		reply(spawn("revise result"), wait), reply(call("review", "piece", "p1", "focus", "verify"), wait),
	}}
	firstReview := &script{turns: []codex.Response{reply(findings(finding(7, 0))), reply(causeReport(7, false, "check sibling"))}}
	o.Reviewer = firstReview
	impl.window = 100
	fixed := reply(submit(handled(7, "fixed", "changed the default")))
	fixed.Usage.Input = 81
	impl.turns = []codex.Response{reply(write("result", "before"), report("done", "initial")), fixed, reply(memoItem("check the shared default", nil))}
	// Exhaust the provider after the cause notice reached the implementer.
	first, err := run(t.Context(), g.ID, o)
	if err == nil || first.Reason != "all_blocked" || len(impl.requests) != 4 {
		t.Fatal(first, err, len(impl.requests))
	}
	before := impl.requests[3]
	if !isMemo(impl.requests[2]) || !strings.Contains(messages(before), "harness 유효") || !strings.Contains(messages(before), "안 닫힌 지적: #7 result · ready") || !strings.Contains(messages(before), "# 지적 (리뷰 2)") {
		t.Fatal("compaction lost unresolved review instruction", messages(before))
	}
	restarted := &script{turns: []codex.Response{reply(write("result", "after"), submit(handled(7, "fixed", "corrected both writers")))}}
	coord := &script{turns: []codex.Response{reply(wait), reply(propose())}}
	jury := &script{turns: []codex.Response{reply(causeReport(7, true, "both writers checked")), reply(reviewPass())}}
	o.Implementer, o.Orchestrator, o.Reviewer = restarted, coord, jury
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || len(restarted.requests) != 1 || len(jury.requests) != 2 {
		t.Fatal(res, err, len(restarted.requests), len(jury.requests))
	}
	after := restarted.requests[0]
	if after.RunID != before.RunID || !reflect.DeepEqual(before.Items, after.Items) {
		t.Fatal("restart lost the original prefix or duplicated the cause notice")
	}
	checkPreviousReport(t, firstReview.requests[1], jury.requests[0], causeReport(7, false, "check sibling"))
	expectOutput(t, coord.requests[1], "wait", "corrected both writers", "check sibling")
}

func restartAfterCauseReport(t *testing.T) {
	t.Parallel()
	g, o, impl := fixture(t, testdir.New(t))
	db := taskDB(t)
	if _, err := db.Exec("create trigger interrupt_cause before update of report on pieces when json_extract(new.report,'$.reviews[#-1].checks[0].closed')=1 begin select raise(abort,'cannot save checked cause'); end"); err != nil {
		t.Fatal(err)
	}
	wait := call("wait", "piece", "p1")
	o.Orchestrator = &script{turns: []codex.Response{reply(spawn("fix output"), wait, call("review", "piece", "p1", "focus", "output"), wait)}}
	o.Reviewer = &script{turns: []codex.Response{reply(findings(finding(7, 0))), reply(causeReport(7, true, "corrected both writers"))}}
	impl.turns = []codex.Response{reply(write("result", "before"), report("done", "initial")), reply(write("result", "after"), submit(handled(7, "fixed", "corrected the default")))}
	if first, err := run(t.Context(), g.ID, o); err == nil || !strings.Contains(err.Error(), "cannot save checked cause") {
		t.Fatal(first, err)
	}
	if _, err := db.Exec("drop trigger interrupt_cause"); err != nil {
		t.Fatal(err)
	}
	coord := &script{turns: []codex.Response{reply(wait), reply(propose())}}
	final := &script{turns: []codex.Response{reply(reviewPass())}}
	o.Orchestrator, o.Implementer, o.Reviewer = coord, new(script), final
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || len(final.requests) != 1 || !strings.Contains(messages(final.requests[0]), "# Task and gate evidence") {
		t.Fatal("restart requested an accepted cause report again", res, err, len(final.requests))
	}
	expectOutput(t, coord.requests[1], "wait", "corrected both writers")
}

func TestRepeatedGateFailureReplacesOnlyItsOwner(t *testing.T) {
	t.Parallel()
	g, o, impl := fixture(t, testdir.New(t))
	setChecks(t, g.Repo, shellLine("if exist result if not exist ready exit /b 1", "test ! -f result || test -f ready"))
	wait := call("wait", "piece", "p1")
	fix := tool("fix", map[string]any{"piece": "p1", "findings": []int{1}})
	local := call("review", "piece", "p1", "focus", "check the piece")
	repair := reply(fix, wait, local, propose())
	coord := &script{turns: []codex.Response{reply(spawn("provide ready"), wait, spawn("other work"), call("wait", "piece", "p2"), propose()), repair, repair, repair}}
	o.Orchestrator = coord
	overflow := codex.Response{Status: "failed", ErrorCode: "context_length_exceeded"}
	jury := &script{turns: []codex.Response{reply(reviewPass()), overflow, reply(memoItem("prior review rationale", nil)), reply(reviewPass()), reply(causeReport(1, true, "ready exists")), reply(reviewPass()), reply(reviewPass())}}
	o.Reviewer = jury
	impl.turns = []codex.Response{
		reply(write("result", "old"), report("done", "initial")), reply(write("other", "preserved"), report("done", "unrelated")),
		reply(submit(handled(1, "rejected", ""))), reply(submit(handled(1, "rejected", ""))),
		reply(write("ready", "yes"), submit(handled(1, "fixed", "the generation step omitted ready"))),
	}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || len(impl.requests) != 5 || len(coord.requests) != 4 {
		t.Fatal(res, err, len(impl.requests), len(coord.requests))
	}
	checkCompactedReview(t, jury.requests)
	old := impl.requests[0].RunID
	if impl.requests[2].RunID != old || impl.requests[3].RunID != old || impl.requests[4].RunID == old || !strings.Contains(messages(impl.requests[4]), "# 앞 시도 요약") {
		t.Fatal("wrong gate failure lineage")
	}
	for _, req := range coord.requests {
		if req.RunID != coord.requests[0].RunID {
			t.Fatal("coordinator replaced during piece repair")
		}
	}
	if got := git(t, g.Repo, "show", res.Commit+":other"); got != "preserved" {
		t.Fatal(got)
	}
}

func checkCompactedReview(t *testing.T, requests []codex.Request) {
	t.Helper()
	if len(requests) != 7 || !isMemo(requests[2]) {
		t.Fatalf("expected a memo before retrying the review: %d requests", len(requests))
	}
	before, after := requests[1], requests[3]
	current := after.Items[len(after.Items)-1].Text
	if before.RunID != after.RunID || !strings.Contains(messages(after), "prior review rationale") ||
		!strings.Contains(current, "check the piece") || !strings.Contains(current, "+old") {
		t.Fatal("compacted reviewer lost its session, rationale or current request", current)
	}
}

func checkReviewContinuation(t *testing.T, req []codex.Request) {
	t.Helper()
	for i := 1; i < len(req); i++ {
		prev := req[i-1]
		if req[i].RunID != prev.RunID || len(req[i].Items) < len(prev.Items) || !reflect.DeepEqual(prev.Items, req[i].Items[:len(prev.Items)]) {
			t.Fatalf("implementer turn %d lost its prefix", i+1)
		}
	}
	if tail := req[2].Items[len(req[2].Items)-1].Text; !strings.Contains(tail, "# 지적 (리뷰 1)") || !strings.Contains(tail, `"number":7`) {
		t.Fatal(tail)
	}
	expectOutput(t, req[3], "report", "error:", "cause")
	expectOutput(t, req[4], "report", "error:", "every")
	if tail := req[5].Items[len(req[5].Items)-1].Text; !strings.Contains(tail, "# 원인 확인") || !strings.Contains(tail, "sibling still writes unfinished") {
		t.Fatal(tail)
	}
}

func checkUsageNotice(t *testing.T, roles ...[]codex.Request) {
	t.Helper()
	for _, requests := range roles {
		for _, req := range requests {
			if strings.Count(req.Instructions, "사용량 줄") != 1 {
				t.Fatalf("missing or duplicate usage notice for %s", req.Model)
			}
		}
	}
}

func TestUnresolvedGateFixStopsTask(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		skip bool
	}{{"piece keeps trying", false}, {"coordinator skips fix", true}} {
		t.Run(tc.name, func(t *testing.T) { checkUnresolvedGateFix(t, tc.skip) })
	}
}

func checkUnresolvedGateFix(t *testing.T, skipFix bool) {
	t.Helper()
	g, o, impl := fixture(t, testdir.New(t))
	g.Criteria[0].Verify = "auto"
	addTask(t, &g, o)
	review := &script{turns: []codex.Response{reply(reviewPass())}}
	o.Reviewer = review
	wait := call("wait")
	repair := reply(tool("fix", map[string]any{"piece": "p2", "findings": []int{1}}), wait, propose())
	coord := &script{turns: []codex.Response{reply(accept("write the outcome test"), wait, spawn("repair"), wait, propose()), repair, repair, repair, repair}}
	if skipFix {
		coord.turns[2] = reply(propose())
	}
	o.Orchestrator = coord
	// This runner's failure is identified by command; the pre-pin reviewer sees the raw output.
	code := shellLine("@if exist feature exit /b 0\r\n@echo FAIL  src/color.test.ts ^> TestOutcome\r\n@exit /b 1\r\n",
		"test -f feature && exit 0\necho 'FAIL  src/color.test.ts > TestOutcome'\nexit 1\n")
	impl.turns = []codex.Response{
		reply(write("check.cmd", code), call("report", "status", "done", "summary", "ready", "command", checkCommand())),
		reply(write("file", "unchanged"), report("done", "ready")),
	}
	for range 4 {
		impl.turns = append(impl.turns, reply(submit(handled(1, "rejected", ""))))
	}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "no_progress" || len(coord.requests) != 5 {
		t.Fatal(res, err, len(coord.requests))
	}
	checkUnrecognizedPreflight(t, review.requests)
	expectOutput(t, coord.requests[1], "propose_done", "cmd:"+checkCommand())
	if skipFix {
		if coord.requests[3].RunID == coord.requests[0].RunID || !strings.Contains(messages(coord.requests[3]), `"intervention_stage":"new_session"`) {
			t.Fatal("earlier repair suppressed coordinator intervention")
		}
		return
	}
	for i, req := range coord.requests {
		if req.RunID != coord.requests[0].RunID {
			t.Fatal("replaced coordinator instead of owning piece")
		}
		if i >= 2 {
			expectOutput(t, req, "propose_done", "same_failure", "no_diff", fmt.Sprintf(`"repeat_count":%d`, i-1))
		}
	}
	if impl.requests[4].RunID == impl.requests[1].RunID {
		t.Fatal("stalled piece retained its session")
	}
}

func checkUnrecognizedPreflight(t *testing.T, requests []codex.Request) {
	t.Helper()
	if len(requests) != 1 {
		t.Fatal("expected only the pre-pin review", len(requests))
	}
	_, evidence, ok := strings.Cut(messages(requests[0]), "고정할 명령: "+checkCommand()+"\n")
	var checks []gate.CheckResult
	if err := json.NewDecoder(strings.NewReader(evidence)).Decode(&checks); !ok || err != nil || len(checks) != 1 {
		t.Fatal("missing pre-pin execution evidence", evidence, err)
	}
	c := checks[0]
	if c.Exit == 0 || !slices.Equal(c.Keys, []string{"cmd:" + checkCommand()}) || !strings.Contains(c.Tail, "src/color.test.ts > TestOutcome") {
		t.Fatal("missing runner output or command failure key", c)
	}
}
