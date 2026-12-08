package taskloop_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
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
	var checked, reviewed atomic.Bool
	f.review = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		if !testdir.ContainsText(q, "# Piece ") {
			return testdir.NoFindings(), nil
		}
		// A previous tool call is part of the conversation, even when the new prompt summarizes the same finding.
		earlierReport := func(text string) bool {
			return slices.ContainsFunc(q.Items, func(i codex.Item) bool { return i.Name == "report" && strings.Contains(i.Arguments, text) })
		}
		switch {
		case testdir.ContainsText(q, again):
			reviewed.Store(earlierReport(issue) && earlierReport(evidence))
			return testdir.NoFindings(), nil
		case testdir.ContainsText(q, "# 원인 확인"):
			checked.Store(earlierReport(issue))
			return respond(call("report", "checks", []session.CauseCheck{check})), nil
		case testdir.ContainsText(q, first):
			return respond(call("report", "findings", []session.Finding{finding})), nil
		}
		return taskUnexpected(q)
	}
	f.finish()
	if !checked.Load() || !reviewed.Load() {
		t.Errorf("previous review conversation available for cause check: %t, re-review: %t", checked.Load(), reviewed.Load())
	}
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
