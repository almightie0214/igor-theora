package flow

import (
	"crypto/sha256"
	"reflect"
	"strings"
	"testing"
)

func mainFallbackFixture(t *testing.T) (Root, ExecutionRequest, SettleCommand) {
	t.Helper()
	r, review := integrationReviewFixture(t)
	review.ReviewIntegration.IntegrationBranchRef = "refs/heads/saved"
	receipt, err := r.SettleDevelopment(t.Context(), review, developmentApplication(t, r, review))
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := r.Claim(t.Context(), ClaimCommand{Project: review.Project, Goal: "goal-id", CommandID: "publish-fallback"})
	if err != nil || claimed.Request == nil {
		t.Fatal(claimed, err)
	}
	q := *claimed.Request
	e := IntegrationMainFallbackEvidence{IntegrationCandidateEvidence: receipt.Readiness.Command.Candidate, Reservation: q.Integration.Identity, MainHead: strings.Repeat("e", 40), Diagnostic: "saved branch is occupied", NotStarted: true}
	result, err := CompleteDevelopmentMainFallbackResult(SettleCommand{Project: q.Project, RunID: q.RunID, CommandID: "fallback", ResultID: "fallback", ReplayClass: ReplayUnknown}, q, e)
	if err != nil {
		t.Fatal(err)
	}
	return r, q, result
}

func TestIntegrationMainFallbackFreshChainAndReplay(t *testing.T) {
	r, q, c := mainFallbackFixture(t)
	joinExecutionFixture(t, r, q.Project, q.RunID)
	p, err := r.PlanDevelopment(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := r.SettleDevelopment(t.Context(), c, DevelopmentExpansionApplication{Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	replay, err := r.SettleDevelopment(t.Context(), c, DevelopmentExpansionApplication{})
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatal(replay, err)
	}
	bundle, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	g := lineageTask(bundle, q.Task).Workflow
	if WorkUsesMainIntegration(g, q.WorkUnit) {
		t.Fatal("old candidate target rewritten")
	}
	for _, n := range p.AddUnits {
		if !WorkUsesMainIntegration(g, n.ID) {
			t.Fatal("fresh attempt did not bind main", n)
		}
	}
	assertHeadChangeRevision(t, r, IntegrationIntent{Request: q}, p)
	queue, err := r.QueryIntegrationQueue(t.Context(), q.Integration.IntegrationGitTargetKey)
	if err != nil || len(queue) != 2 || queue[0].Reserved || !queue[1].Reserved {
		t.Fatal(queue, err)
	}
	var intents int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_intents").Scan(&intents); err != nil || intents != 0 {
		t.Fatal(intents, err)
	}
}

func TestIntegrationMainFallbackRejectsUnsafeEvidence(t *testing.T) {
	for _, kind := range []string{"started", "main", "candidate", "reservation", "intent"} {
		t.Run(kind, func(t *testing.T) {
			r, q, c := mainFallbackFixture(t)
			var e IntegrationMainFallbackEvidence
			if err := decodeReviewJSON(c.Outputs[0].Payload, &e); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "started":
				e.NotStarted = false
			case "main":
				e.IntegrationCandidateEvidence.IntegrationBranchRef = "refs/heads/main"
			case "candidate":
				e.IntegrationCandidateEvidence.Binding.Tree = strings.Repeat("f", 40)
			case "reservation":
				e.Reservation = "foreign"
			case "intent":
				if _, err := r.AdmitIntegration(t.Context(), AdmitIntegrationCommand{Request: q, CommandID: "intent", Candidate: e.IntegrationCandidateEvidence}); err != nil {
					t.Fatal(err)
				}
			}
			c.Outputs[0].Payload = canonicalJSON(e)
			c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
			joinExecutionFixture(t, r, q.Project, q.RunID)
			p, err := r.PlanDevelopment(t.Context(), c)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = r.SettleDevelopment(t.Context(), c, DevelopmentExpansionApplication{Plan: p}); err == nil {
				t.Fatal("unsafe fallback accepted")
			}
		})
	}
}
