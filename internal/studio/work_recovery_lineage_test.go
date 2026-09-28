package studio

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestWorkRecoveryMissingIntermediateKeepsOriginalAccount(t *testing.T) {
	s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
	b := recoveryBinding(*old.Admission.Origin.NodeRun)
	b.SourceNode, b.SourceRun = "intermediate", "unadmitted-run"
	b.Sources = append(b.Sources, WorkRecoverySource{Node: b.SourceNode, Runs: []string{b.SourceRun}})
	b.SourceNode, b.SourceRun = "second-intermediate", "second-unadmitted-run"
	b.Sources = append(b.Sources, WorkRecoverySource{Node: b.SourceNode, Runs: []string{b.SourceRun}})
	evidence, err := s.QueryWorkRecovery(t.Context(), b)
	if err != nil || !evidence.FreshEligible || evidence.Budget == nil || evidence.Budget.Source != terminal.Budget.Limits.Source {
		t.Fatal("missing intermediate discarded original account", evidence, err)
	}
	c := recoveryCommand(t, old, fix.Crew)
	c.Origin.NodeRun.FreshRecovery = &b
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
	b := recoveryBinding(*old.Admission.Origin.NodeRun)
	b.Sources = append(b.Sources, WorkRecoverySource{Node: "middle", Runs: []string{"middle-run"}}, WorkRecoverySource{Node: "last", Runs: []string{"last-run"}})
	b.SourceNode, b.SourceRun = "last", "last-run"
	orphan, _ := json.Marshal(DispatchEvidence{Reservation: ReservationResult{Binding: CallBinding{Project: b.Project, RunID: "middle-run", AgentRun: "orphan"}}})
	if _, err := s.db.Exec(`INSERT INTO studio_http_intents VALUES('orphan','orphan','orphan',?)`, orphan); err != nil {
		t.Fatal(err)
	}
	c := recoveryCommand(t, old, fix.Crew)
	c.Origin.NodeRun.FreshRecovery = &b
	if _, err := s.AdmitFreshWork(t.Context(), c); !errors.Is(err, ErrConflict) {
		t.Fatal("intermediate orphan bypassed", err)
	}
}
