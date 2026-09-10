//go:build theora_fixture && windows

package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestSessionTwoFindingRounds(t *testing.T) {
	f := newSessionFixture(t)
	f.findings.Store(2)
	f.bundle.Tasks = f.bundle.Tasks[:1]
	f.bundle.Edges = nil
	f.api(t, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "triage-publish", Bundle: f.bundle}, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "triage-policy", Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "fixture"}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "triage-scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	approved, confirmed := map[string]bool{}, map[string]uint32{}
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		var gates []sessionGate
		f.api(t, "/api/development/gates", localQuery{Project: "project"}, &gates)
		for _, g := range gates {
			if !approved[g.Run] {
				f.approve(t, g)
				approved[g.Run] = true
			}
		}
		var triages []sessionTriage
		f.api(t, "/api/development/triages", localQuery{Project: "project"}, &triages)
		for _, triage := range triages {
			if confirmed[triage.Run] != 0 {
				continue
			}
			kind := "local"
			if triage.Round == 3 {
				kind = "structural"
			}
			c := sessionTriageCommand{Project: "project", Run: triage.Run, ReviewDigest: triage.ReviewDigest, Confirmed: []flow.ConfirmedFinding{{ID: "finding", Kind: kind}}}
			f.api(t, "/api/development/triage/confirm", c, nil)
			confirmed[triage.Run] = triage.Round
			t.Logf("confirmed fresh triage round %d mode %s", triage.Round, kind)
		}
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" {
			t.Fatal(observation)
		}
		state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), "project", "goal")
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks["A"] == flow.TaskSucceeded {
			if len(confirmed) != 2 || len(approved) != 3 {
				t.Fatal("round counts", confirmed, approved)
			}
			t.Log("two distinct source Review/triage/Fix rounds, original Crew resume and isolated Fixer, exact publication")
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("triage fixture timeout")
}
