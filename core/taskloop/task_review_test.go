package taskloop_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 32: the piece records how it handled a finding, and its review, cause check and re-review share one conversation.
func TestTaskPieceReviewHistory(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	const first = "Review the chapter heading."
	const again = "Check the corrected heading again."
	const issue = "The chapter has no heading."
	const cause = "The title was omitted from the chapter template."
	const evidence = "The corrected template includes the title."
	finding := session.Finding{Number: 1, Location: "document.txt", Observation: issue, Expected: "Start with a title."}
	fix := session.Disposition{Number: 1, Action: "fixed", Cause: cause, Reason: "Added the title to the template."}
	check := session.CauseCheck{Number: 1, Closed: true, Reason: evidence}
	f.coord = turns(respond(call("spawn", "description", "Write the opening chapter"), call("wait"), call("review", "piece", "p1", "focus", first), call("wait"), call("review", "piece", "p1", "focus", again), call("propose_done", "reason", "chapter reviewed")))
	f.impl = turns(respond(write("document.txt", "Opening paragraph."), done()), respond(write("document.txt", "# Chapter one\nOpening paragraph."), call("report", "status", "done", "summary", "Restored heading", "dispositions", []session.Disposition{fix})))
	checkHistory := func(prompt string, reply codex.Response, reports ...string) testdir.Answer {
		return testdir.Check(reply, func(q codex.Request) {
			if !testdir.ContainsText(q, prompt) || !testdir.ContainsText(q, "# Piece ") {
				t.Errorf("review did not receive %q for the piece", prompt)
			}
			for _, text := range reports {
				if !slices.ContainsFunc(q.Items, func(i codex.Item) bool { return i.Name == "report" && strings.Contains(i.Arguments, text) }) {
					t.Errorf("review did not retain the previous report %q", text)
				}
			}
		})
	}
	f.review = testdir.Steps(
		checkHistory(first, respond(call("report", "findings", []session.Finding{finding}))),
		checkHistory("# 원인 확인", respond(call("report", "checks", []session.CauseCheck{check})), issue),
		checkHistory(again, testdir.NoFindings(), issue, evidence),
		checkHistory("# Task and gate evidence", testdir.NoFindings(), issue, evidence),
	)
	f.finish()
	taskCheckReviewRecord(t, f, "Write the opening chapter", finding, fix)
}

func taskCheckReviewRecord(t *testing.T, f *taskFixture, description string, finding session.Finding, fix session.Disposition) {
	t.Helper()
	pieces := f.pieces()
	for _, raw := range pieces {
		var p struct {
			Description string
			Report      struct {
				Reviews []struct {
					Findings     []session.Finding
					Dispositions []session.Disposition
				}
			}
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if p.Description != description {
			continue
		}
		for _, review := range p.Report.Reviews {
			if slices.Contains(review.Findings, finding) && slices.Contains(review.Dispositions, fix) {
				return
			}
		}
	}
	t.Fatalf("piece review has no recorded fix for %q", finding.Observation)
}

// Two pieces can finish repairs in either order. Each must get its own
// verdict, and the final review must retain both checks in the same history.
func TestTaskSharedReviewAfterParallelRepairs(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.coord = turns(
		respond(call("spawn", "description", "write chapter one"), call("spawn", "description", "write chapter two"),
			call("wait"), call("wait"), call("propose_done", "reason", "chapters written")),
		respond(call("fix", "piece", "p1", "findings", []int{1}), call("fix", "piece", "p2", "findings", []int{2}),
			call("wait"), call("wait"), call("propose_done", "reason", "headings added")),
	)
	f.impl = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		file, title, number := "one.txt", "One", 1
		if testdir.ContainsText(q, "write chapter two") {
			file, title, number = "two.txt", "Two", 2
		}
		if testdir.ContainsText(q, "heading missing") {
			// Exercise both file replacement tools while the other piece saves its work.
			fix := gateFixed("added heading to "+file, number)
			if number == 1 {
				return respond(call("edit", "path", file, "old", title, "new", "# "+title), fix), nil
			}
			return respond(write(file, "# "+title), fix), nil
		}
		return respond(write(file, title), done()), nil
	}
	findings := []session.Finding{
		{Number: 1, Location: "one.txt", Observation: "first heading missing", Expected: "# One"},
		{Number: 2, Location: "two.txt", Observation: "second heading missing", Expected: "# Two"},
	}
	check := func(_ *http.Request, q codex.Request) (codex.Response, error) {
		prompt := q.Items[len(q.Items)-1].Text
		for _, finding := range findings {
			if strings.Contains(prompt, "\nwrite chapter "+strings.TrimSuffix(finding.Location, ".txt")) {
				return gateClosed(true, finding.Number), nil
			}
		}
		t.Errorf("expected a piece cause check, got %.200s", prompt)
		return testdir.NoFindings(), nil
	}
	f.review = testdir.Steps(testdir.Fixed(respond(call("report", "findings", findings))), check, check,
		testdir.Check(testdir.NoFindings(), func(q codex.Request) {
			var checked []int
			for _, item := range q.Items {
				if item.Name != "report" {
					continue
				}
				var report session.Report
				if json.Unmarshal([]byte(item.Arguments), &report) == nil && len(report.Checks) == 1 {
					checked = append(checked, report.Checks[0].Number)
				}
			}
			slices.Sort(checked)
			if !slices.Equal(checked, []int{1, 2}) {
				t.Errorf("cause checks retained at final review: %v", checked)
			}
		}))
	f.finish()
	if f.git("show", "main:one.txt") != "# One" || f.git("show", "main:two.txt") != "# Two" {
		t.Fatal("parallel repairs were not applied together")
	}
}

// The check failure has its own finding 1. It must not replace the reviewer's
// list or break the two unsuccessful repairs assigned to the same piece.
func TestTaskRepeatedReviewStops(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	testdir.Write(t, filepath.Join(f.opts.Home, "config", "theora.json"), strings.ReplaceAll(settings, `"context_window":1000`, `"context_window":300000`))
	gateBase(f, gate.Definition{Prepare: []string{}, Checks: []gate.Check{{Run: "git grep -q ready HEAD -- status.txt"}}}, map[string]string{"status.txt": "ready"})
	proposals := []codex.Response{gatePropose(call("propose_done", "reason", "ready"))}
	edits := []codex.Response{respond(write("document.txt", "untitled"), done())}
	var reviews []codex.Response
	for _, n := range []int{5, 1, 6, 7, 8, 9} {
		if n != 1 {
			issue := session.Finding{Number: n, Location: "document.txt", Observation: "missing heading", Expected: "add heading"}
			if n != 5 {
				issue.Reraises = n - 1
			}
			reviews = append(reviews, respond(call("report", "findings", []session.Finding{issue})))
		}
		if n == 9 {
			break
		}
		proposals = append(proposals, gateRepair("p1", n))
		if n == 1 {
			edits = append(edits, respond(write("status.txt", "ready"), gateFixed("fixed status", 1)))
			continue
		}
		disposition := session.Disposition{Number: n, Action: "rejected", Reason: fmt.Sprintf("dispute heading %d", n)}
		items := []codex.Item{write("notes.txt", disposition.Reason)}
		if n == 5 {
			items = append(items, write("status.txt", "draft"))
		}
		edits = append(edits, respond(append(items, call("report", "status", "done", "summary", "updated notes", "dispositions", []session.Disposition{disposition}))...))
	}
	// Total input crosses 100K before a single request does. Trim between
	// linked findings 5 and 6 without resetting the replacement due at 7.
	edits[0].Usage.Input, edits[1].Usage.Input, edits[2].Usage.Input = 60_000, 99_999, 100_000
	edits[3].Usage.Input = 110_000
	f.coord, f.impl, f.review = turns(proposals...), turns(edits...), turns(reviews...)
	reviewer, author := gateRecord(&f.review), gateRecord(&f.impl)
	f.finish()
	if result := f.result(); result.Reason != "no_progress" || result.Round != 6 {
		t.Fatalf("repeated reviews: %+v", result)
	}
	checkRepairEvidence(t, reviewer()[1:2])
	checkRepairHistory(t, author(), edits)
	log := f.log.String()
	for _, stage := range []string{"feedback", "piece_fix", "split", "stop"} {
		var found bool
		_, log, found = strings.Cut(log, "harness: "+stage+" (")
		if !found {
			t.Fatalf("missing %s in %s", stage, f.log.String())
		}
	}
}

func checkRepairHistory(t *testing.T, attempts []codex.Request, edits []codex.Response) {
	t.Helper()
	if testdir.ToolOutput(attempts[2], edits[0].Items[0].CallID) == "" {
		t.Error("trimmed on cumulative input despite a 99,999-token last call")
	}
	if testdir.ToolOutput(attempts[3], edits[2].Items[0].CallID) != "" || !testdir.ContainsText(attempts[3], "fixed status") {
		t.Error("large repair did not get a fresh session with the last summary")
	}
	if testdir.ToolOutput(attempts[4], edits[3].Items[0].CallID) != "" || !testdir.ContainsText(attempts[4], "dispute heading 6") {
		t.Error("trimming interfered with replacement after two failed repairs")
	}
}

// When the earlier review falls out of context the candidate must be legible on its own.
func TestTaskReviewRestoresPatchAfterCompaction(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.coord = turns(respond(call("spawn", "description", "write document"), call("wait"), call("review", "piece", "p1", "focus", "check content"), call("propose_done", "reason", "published")))
	f.review = testdir.Steps(
		testdir.Fixed(testdir.NoFindings()),
		func(_ *http.Request, q codex.Request) (codex.Response, error) {
			if !strings.Contains(q.Items[len(q.Items)-1].Text, "와 동일] diff --git a/document.txt") || !testdir.ContainsText(q, "+ready") {
				t.Error("missing reference to active patch")
			}
			return codex.Response{}, &testdir.HTTPError{Status: 400, Body: `{"error":{"code":"context_length_exceeded","message":"context window full"}}`}
		},
		testdir.Fixed(respond(codex.Item{Kind: "message", Role: "assistant", Text: `{"plan":"","remaining":[],"findings":[],"blockers":[],"discarded":[],"decisions":[],"title":"Review","decision":"Reviewed","history":"Checked document","instructions":[]}`})),
		testdir.Check(testdir.NoFindings(), func(q codex.Request) {
			latest := q.Items[len(q.Items)-1].Text
			if !strings.Contains(latest, "# Task and gate evidence") || !strings.Contains(latest, "+ready") || strings.Contains(latest, "와 동일]") {
				t.Error("compacted review is missing the complete candidate patch")
			}
		}))
	f.finish()
}

func TestTaskReviewBoundsInlineDiff(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.coord = turns(respond(call("spawn", "description", "publish data", "wait", true),
		call("review", "piece", "p1", "focus", "verify data"), call("propose_done", "reason", "ready")))
	data := strings.Repeat("generated-record\n", 1500) + "sk-" + strings.Repeat("fictional", 3)
	files := []codex.Item{write("data.txt", data), write("document.txt", "ready")}
	for i := range 6 {
		files = append(files, write(fmt.Sprintf("part%d.txt", i), strings.Repeat("chapter ", 1600)))
	}
	f.impl = turns(respond(append(files, done())...))
	reviews := gateRecord(&f.review)
	f.finish()
	requests := reviews()
	if len(requests) != 2 || f.file("data.txt") != data {
		t.Fatal("expected both reviews and all generated records")
	}
	if !strings.Contains(requests[1].Items[len(requests[1].Items)-1].Text, "added line matches a credential pattern") {
		t.Error("gate did not analyze the omitted lines")
	}
	for _, q := range requests {
		prompt := q.Items[len(q.Items)-1].Text
		_, patch, ok := strings.Cut(prompt, "diff --git a/data.txt b/data.txt")
		if !ok || len(patch) > 64<<10 || strings.Contains(patch, "generated-record") ||
			!strings.Contains(patch, "바이트") || !strings.Contains(patch, "read") ||
			!strings.Contains(patch, "diff --git a/document.txt") || !strings.Contains(patch, "diff --git a/part5.txt") {
			t.Errorf("unexpected review patch (%d bytes): %.200s", len(patch), patch)
		}
	}
}

func checkRepairEvidence(t *testing.T, requests []codex.Request) {
	t.Helper()
	e := gateEvidenceFor(t, requests)
	if len(e.PreviousFindings) != 1 || e.PreviousFindings[0].Number != 5 ||
		!strings.Contains(string(e.PieceReports), "dispute heading 5") || strings.Contains(string(e.PieceReports), "missing heading") ||
		!strings.Contains(string(e.PieceReports), "status.txt") {
		t.Fatalf("lost review across failed check: %+v", e)
	}
}
