package taskloop_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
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
	d, err := f.opts.Store.ConsoleDetail(t.Context(), f.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range d.Pieces {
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
		if testdir.ContainsText(q, "# Piece p2") {
			file, title, number = "two.txt", "Two", 2
		}
		if testdir.ContainsText(q, "# 지적") {
			return respond(write(file, "# "+title), gateFixed("added heading to "+file, "", number)), nil
		}
		return respond(write(file, title), done()), nil
	}
	findings := []session.Finding{
		{Number: 1, Location: "one.txt", Observation: "first heading missing", Expected: "# One"},
		{Number: 2, Location: "two.txt", Observation: "second heading missing", Expected: "# Two"},
	}
	check := func(_ *http.Request, q codex.Request) (codex.Response, error) {
		if strings.Contains(q.Items[len(q.Items)-1].Text, "# Piece p2") {
			return gateClosed(true, 2), nil
		}
		return gateClosed(true, 1), nil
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
		t.Fatal("parallel repairs did not land together")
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
