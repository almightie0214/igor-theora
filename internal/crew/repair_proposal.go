package crew

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// RepairAction is advice for Maestro policy, never an executable Flow command.
type RepairAction string

const (
	RepairReprepare           RepairAction = "reprepare"
	RepairOriginalImplementer RepairAction = "original_implementer_resume"
	RepairIsolatedFixer       RepairAction = "isolated_fixer"
	RepairPark                RepairAction = "park"
	RepairUserDecision        RepairAction = "user_decision"
)

// RepairProposal binds diagnosis to supplied conflict evidence. Crew validates
// shape only. Flow/Maestro must authenticate source, current revision/head,
// scope, budget and effect settlement before deciding or admitting any repair.
// References are opaque; Crew neither imports Flow types nor reads its store.
type RepairProposal struct {
	Investigation      *InvestigationProposal `json:"investigation,omitempty"`
	Prerequisite       *PrerequisiteProposal  `json:"prerequisite,omitempty"`
	Contract           OutputContract         `json:"contract"`
	Summary            string                 `json:"summary"`
	SourceNotification string                 `json:"source_notification"`
	ExpectedRevision   uint64                 `json:"expected_revision"`
	Target             string                 `json:"target"`
	Head               string                 `json:"head"`
	Implementation     string                 `json:"implementation"`
	MergeBases         []string               `json:"merge_bases"`
	EvidenceReference  string                 `json:"evidence_reference"`
	EffectState        string                 `json:"effect_state"`
	Action             RepairAction           `json:"action"`
	Rationale          string                 `json:"rationale"`
}

// ValidateRepairProposal does not grant authority, accept an Artifact or certify
// semantic safety. Unknown actions (including Graph redesign) fail closed.
func ValidateRepairProposal(p RepairProposal) error {
	if p.Investigation != nil {
		return validateInvestigationProposal(p)
	}
	if p.Prerequisite != nil {
		return ValidatePrerequisiteProposal(p)
	}
	if p.Contract != OutputRepairProposal || p.ExpectedRevision == 0 {
		return fmt.Errorf("repair proposal requires contract and source revision")
	}
	switch p.Action {
	case RepairReprepare, RepairOriginalImplementer, RepairIsolatedFixer, RepairPark, RepairUserDecision:
	default:
		return fmt.Errorf("unsupported repair proposal action %q", p.Action)
	}
	for _, field := range []struct{ name, value string }{
		{"summary", p.Summary}, {"source notification", p.SourceNotification},
		{"target", p.Target}, {"head", p.Head}, {"implementation", p.Implementation},
		{"evidence reference", p.EvidenceReference}, {"effect state", p.EffectState},
		{"rationale", p.Rationale},
	} {
		if !utf8.ValidString(field.value) || strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("repair proposal requires valid %s", field.name)
		}
	}
	if len(p.MergeBases) == 0 {
		return fmt.Errorf("repair proposal requires merge-base lineage")
	}
	seen := make(map[string]bool)
	for _, base := range p.MergeBases {
		if err := addIdentity(seen, base, true, "merge base"); err != nil {
			return err
		}
	}
	return nil
}
