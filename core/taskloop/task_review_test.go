package taskloop_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 32: the piece records how it handled a finding, its review, cause check and
// re-review share one conversation, and the re-review reads the implementer's fix.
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
	const heading = "# Chapter one"
	fixHeading := call("shell", "command", `node -e "require('fs').writeFileSync('document.txt','`+heading+`')"`)
	readHeading := call("shell", "command", `node -e "process.stdout.write(require('fs').readFileSync('document.txt','utf8'))"`)
	f.impl = turns(respond(write("document.txt", "Opening paragraph."), done()), respond(fixHeading, call("report", "status", "done", "summary", "Restored heading", "dispositions", []session.Disposition{fix})))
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
		checkHistory(again, respond(readHeading), issue, evidence),
		testdir.Check(testdir.NoFindings(), func(q codex.Request) {
			if out := testdir.ToolOutput(q, ""); !strings.Contains(out, heading) {
				t.Errorf("re-review read %q, want the implementer's fix", out)
			}
		}),
		testdir.Fixed(testdir.NoFindings()),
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
