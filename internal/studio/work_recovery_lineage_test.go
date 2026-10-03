package studio

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestWorkRecoveryMissingIntermediateKeepsOriginalAccount(t *testing.T) {
	s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
	b := recoveryBinding(*old.Admission.Origin.WorkExecution)
	b.SourceWorkUnit, b.SourceRun = "intermediate", "unadmitted-run"
	b.Sources = append(b.Sources, WorkRecoverySource{WorkUnit: b.SourceWorkUnit, Runs: []string{b.SourceRun}})
	b.SourceWorkUnit, b.SourceRun = "second-intermediate", "second-unadmitted-run"
	b.Sources = append(b.Sources, WorkRecoverySource{WorkUnit: b.SourceWorkUnit, Runs: []string{b.SourceRun}})
	evidence, err := s.QueryWorkRecovery(t.Context(), b)
	if err != nil || !evidence.FreshEligible || evidence.Budget == nil || evidence.Budget.Source != terminal.Budget.Limits.Source {
		t.Fatal("missing intermediate discarded original account", evidence, err)
	}
	c := recoveryCommand(t, old, fix.Crew)
	c.Origin.WorkExecution.FreshRecovery = &b
	m, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	loop, fresh, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil || !fresh || loop.Budget.Identity != terminal.Budget.Identity || loop.Budget.InputTokens != 123 {
		t.Fatal("transitive recovery reset accounting", loop, err)
	}
}

func TestWorkRecoveryMissingIntermediateKeepsOrphanFence(t *testing.T) {
	s, fix, old, _ := fixFixture(t, "original_implementer_resume")
	b := recoveryBinding(*old.Admission.Origin.WorkExecution)
	b.Sources = append(b.Sources, WorkRecoverySource{WorkUnit: "middle", Runs: []string{"middle-run"}}, WorkRecoverySource{WorkUnit: "last", Runs: []string{"last-run"}})
	b.SourceWorkUnit, b.SourceRun = "last", "last-run"
	orphan, _ := json.Marshal(DispatchEvidence{Operation: CallOperation{Binding: CallBinding{Project: b.Project, RunID: "middle-run", AgentRun: "orphan"}}})
	if _, err := s.db.Exec(`INSERT INTO studio_http_intents VALUES('orphan','{"Kind":"studio","Project":"p","Studio":{"AgentRun":"orphan","Execution":"orphan","Epoch":1,"ClaimToken":"orphan"}}','orphan',?)`, orphan); err != nil {
		t.Fatal(err)
	}
	c := recoveryCommand(t, old, fix.Crew)
	c.Origin.WorkExecution.FreshRecovery = &b
	if _, err := s.AdmitFreshWork(t.Context(), c); !errors.Is(err, ErrConflict) {
		t.Fatal("intermediate orphan bypassed", err)
	}
}
