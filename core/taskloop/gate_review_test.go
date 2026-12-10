package taskloop_test

import (
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
)

// Behavior 44: final review returns unmet criteria to the owning piece, continues the same review conversation, and compares check times with the project's last pass.
func TestGateContinuesFinalReview(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	firstReview := gateRecord(&f.review)
	f.finish()
	previous := gateEvidenceFor(t, firstReview()).Times.Current

	f.task.ID = ""
	f.task.Outcome = "Publish the release document"
	f.task.Criteria[0].Text = "The document announces the release date"
	f.coord = turns(gatePropose(false, call("propose_done", "reason", "document ready")), gateRepair("p1", 8))
	f.impl = turns(respond(write("document.txt", "Release pending"), done()),
		respond(write("document.txt", "Release on 2 May"), gateFixed("included the release date", "", 8)))
	const observation = "the release date is missing"
	finding := call("report", "findings", []session.Finding{{Number: 8, Location: "document.txt", Observation: observation, Expected: "state the release date"}})
	f.review = turns(respond(finding), gateClosed(true, 8), testdir.NoFindings())
	authors, reviewer := gateRecord(&f.impl), gateRecord(&f.review)
	f.finish()
	if !gateMessageContains(authors(), "# 지적", "document.txt", observation) || f.git("show", "main:document.txt") != "Release on 2 May" {
		t.Fatal("release date finding did not return to the document author for correction")
	}
	requests := reviewer()
	e := gateEvidenceFor(t, requests)
	var prior gate.CheckTimes
	if err := json.Unmarshal(e.Times.Previous, &prior); err != nil || previous.Total <= 0 || prior.Total != previous.Total ||
		!slices.Equal(prior.Checks, previous.Checks) || e.Times.Current.Total <= 0 {
		t.Fatalf("previous pass %v, comparison %s, current %v", previous, e.Times.Previous, e.Times.Current)
	}
	// The reviewer's own tool call distinguishes conversation history from a summary of its finding.
	for _, q := range requests {
		if gateMessageContains([]codex.Request{q}, "+Release on 2 May") &&
			slices.ContainsFunc(q.Items, func(item codex.Item) bool {
				return item.Kind == "function_call" && item.Name == "report" && strings.Contains(item.Arguments, observation)
			}) {
			return
		}
	}
	t.Fatal("review of the corrected diff lost the reviewer's earlier finding")
}
