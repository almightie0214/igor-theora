package flow

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestIntegrationIntentRejectsStaleAndMismatchedEvidence(t *testing.T) {
	cases := []struct {
		name   string
		change func(*AdmitIntegrationCommand)
	}{
		{"head", func(c *AdmitIntegrationCommand) { c.Candidate.Binding.Head = strings.Repeat("e", 40) }},
		{"commit", func(c *AdmitIntegrationCommand) { c.Candidate.Binding.Commit = strings.Repeat("e", 40) }},
		{"candidate", func(c *AdmitIntegrationCommand) { c.Candidate.Binding.Candidate.Digest[0]++ }},
		{"gate", func(c *AdmitIntegrationCommand) { c.Candidate.Binding.Gate.Digest[0]++ }},
		{"target", func(c *AdmitIntegrationCommand) { c.Candidate.IntegrationGitTargetKey = "other/main" }},
		{"ref", func(c *AdmitIntegrationCommand) { c.Candidate.IntegrationBranchRef = "refs/heads/a..b" }},
		{"implementation", func(c *AdmitIntegrationCommand) { c.Candidate.ImplementationCommit = "mutable" }},
		{"preparation provenance", func(c *AdmitIntegrationCommand) { c.Candidate.PrepareRun = "other" }},
		{"reservation", func(c *AdmitIntegrationCommand) { c.Request.Integration.Identity = "stale" }},
		{"round", func(c *AdmitIntegrationCommand) { c.Request.Integration.Round++ }},
		{"execution", func(c *AdmitIntegrationCommand) { c.Request.RunID += "-forged" }},
		{"work-unit", func(c *AdmitIntegrationCommand) { c.Request.WorkUnit = "forged" }},
		{"unreviewed", func(c *AdmitIntegrationCommand) { delete(c.Request.Inputs, "review") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, c := integrationPublishFixture(t)
			tc.change(&c)
			if _, err := r.AdmitIntegration(context.Background(), c); err == nil {
				t.Fatal("admitted invalid evidence")
			}
			assertNoIntegrationIntent(t, r)
		})
	}
}

func assertNoIntegrationIntent(t *testing.T, r Root) {
	t.Helper()
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_intents").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}

func TestIntegrationIntentRejectsUnreservedAndExpiredClaim(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(map[bool]string{false: "released", true: "expired"}[expired], func(t *testing.T) {
			r, c := integrationPublishFixture(t)
			if expired {
				if _, err := r.store.db.Exec("UPDATE flow_work_progress SET state='pending' WHERE project=? AND current_execution=?", c.Request.Project, c.Request.RunID); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := r.store.db.Exec("UPDATE flow_integration_queue SET reserved=0"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := r.AdmitIntegration(context.Background(), c); !errors.Is(err, ErrStaleRun) {
				t.Fatal(err)
			}
			assertNoIntegrationIntent(t, r)
		})
	}
}

func TestIntegrationIntentRevalidatesStoredVerdict(t *testing.T) {
	r, c := integrationPublishFixture(t)
	v := ReviewVerdict{Binding: c.Candidate.Binding, Verdict: DevelopmentChangesRequested, Findings: []ReviewFinding{}}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	material, err := r.ReadClaimMaterial(context.Background(), c.Request)
	if err != nil {
		t.Fatal(err)
	}
	review := material.Inputs["review"]
	review.Payload = raw
	material.Inputs["review"] = review
	if err := validateIntegrationEvidence(c.Candidate, *c.Request.Integration, material.Inputs); !errors.Is(err, ErrInvalidResult) {
		t.Fatal(err)
	}
	assertNoIntegrationIntent(t, r)
}

func TestIntegrationIntentAtomicReceiptFailure(t *testing.T) {
	r, c := integrationPublishFixture(t)
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_intent BEFORE INSERT ON flow_receipts WHEN NEW.command_id='intent' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if out, err := r.AdmitIntegration(context.Background(), c); err == nil || out.MutationAllowed {
		t.Fatal(out, err)
	}
	assertNoIntegrationIntent(t, r)
	if _, err := r.store.db.Exec("DROP TRIGGER fail_intent"); err != nil {
		t.Fatal(err)
	}
	if out, err := r.AdmitIntegration(context.Background(), c); err != nil || !out.MutationAllowed {
		t.Fatal(out, err)
	}
	c.Candidate.Binding.Tree = strings.Repeat("e", 40)
	if _, err := r.AdmitIntegration(context.Background(), c); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
}

func TestIntegrationIntentProducerBindings(t *testing.T) {
	inputs := map[string]ClaimArtifact{"preparation": {Binding: ArtifactBinding{ID: "prepared"}}, "gate": {Binding: ArtifactBinding{ID: "gated"}}}
	result := SettleCommand{Class: "success", Outcome: "pass", EffectState: "settled"}
	bound := map[string]ArtifactBinding{"preparation": inputs["preparation"].Binding, "gate": inputs["gate"].Binding}
	if err := validateIntegrationProducerResult(canonicalJSON(result), canonicalJSON(bound), DevelopmentReview, DevelopmentReviewPassed, inputs); err != nil {
		t.Fatal(err)
	}
	bound["gate"] = ArtifactBinding{ID: "old-gate"}
	if err := validateIntegrationProducerResult(canonicalJSON(result), canonicalJSON(bound), DevelopmentReview, DevelopmentReviewPassed, inputs); !errors.Is(err, ErrInvalidResult) {
		t.Fatal(err)
	}
	result.EffectState = "unknown"
	if err := validateIntegrationProducerResult(canonicalJSON(result), canonicalJSON(bound), DevelopmentReview, DevelopmentReviewPassed, inputs); !errors.Is(err, ErrInvalidResult) {
		t.Fatal(err)
	}
}

func TestIntegrationIntentConcurrentCommandsCreateOneIntent(t *testing.T) {
	r, c := integrationPublishFixture(t)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, id := range []string{"one", "two"} {
		go func(id string) {
			<-start
			command := c
			command.CommandID = id
			_, err := r.AdmitIntegration(context.Background(), command)
			results <- err
		}(id)
	}
	close(start)
	first, second := <-results, <-results
	if !((first == nil && errors.Is(second, ErrIntegrationIntentExists)) || (second == nil && errors.Is(first, ErrIntegrationIntentExists))) {
		t.Fatal(first, second)
	}
}
