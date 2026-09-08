package crew

import (
	"encoding/json"
	"reflect"
	"testing"
)

func repairProposalFixture() RepairProposal {
	return RepairProposal{Contract: OutputRepairProposal, Summary: "conflict", SourceNotification: "notification-1", ExpectedRevision: 7, Target: "target-1", Head: "H", Implementation: "C", MergeBases: []string{"base"}, EvidenceReference: "conflict-object", EffectState: "ended", Action: RepairIsolatedFixer, Rationale: "local repair within scope"}
}

func TestRepairProposalContract(t *testing.T) {
	for _, action := range []RepairAction{RepairReprepare, RepairOriginalImplementer, RepairIsolatedFixer, RepairPark, RepairUserDecision} {
		p := repairProposalFixture()
		p.Action = action
		if err := ValidateRepairProposal(p); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var again RepairProposal
		if err := json.Unmarshal(raw, &again); err != nil || !reflect.DeepEqual(p, again) {
			t.Fatalf("proposal round trip: %s: %v", raw, err)
		}
	}
}

func TestRepairProposalRejectsInvalidShape(t *testing.T) {
	for name, change := range map[string]func(*RepairProposal){
		"contract":       func(p *RepairProposal) { p.Contract = OutputReview },
		"revision":       func(p *RepairProposal) { p.ExpectedRevision = 0 },
		"notification":   func(p *RepairProposal) { p.SourceNotification = "" },
		"target":         func(p *RepairProposal) { p.Target = "" },
		"head":           func(p *RepairProposal) { p.Head = "" },
		"implementation": func(p *RepairProposal) { p.Implementation = "" },
		"lineage":        func(p *RepairProposal) { p.MergeBases = nil },
		"duplicate base": func(p *RepairProposal) { p.MergeBases = []string{"base", "base"} },
		"blank base":     func(p *RepairProposal) { p.MergeBases = []string{" "} },
		"evidence":       func(p *RepairProposal) { p.EvidenceReference = "" },
		"effect":         func(p *RepairProposal) { p.EffectState = "" },
		"summary":        func(p *RepairProposal) { p.Summary = " " },
		"rationale":      func(p *RepairProposal) { p.Rationale = "" },
		"utf8":           func(p *RepairProposal) { p.Rationale = "\xff" },
		"graph mutation": func(p *RepairProposal) { p.Action = "graph.apply" },
		"staffing":       func(p *RepairProposal) { p.Action = "staffing.request" },
	} {
		t.Run(name, func(t *testing.T) {
			p := repairProposalFixture()
			change(&p)
			if err := ValidateRepairProposal(p); err == nil {
				t.Fatal("accepted invalid proposal")
			}
		})
	}
}
