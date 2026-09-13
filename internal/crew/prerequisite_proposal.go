package crew

import "fmt"

// This mirrors the closed owner command's design fields without owning Graph
// types, lifecycle, scheduling, or Tool authority.
type PrerequisiteProposal struct {
	Source           string
	ExpectedRevision struct {
		ID            string
		Revision      uint64
		SchemaVersion uint32
		ContentDigest [32]byte
	}
	After, Before, Reason, Work, Result, Role, Input, Output string
}

func ValidatePrerequisiteProposal(p RepairProposal) error {
	d := p.Prerequisite
	if d == nil || p.Contract != OutputRepairProposal || p.Action != "insert_prerequisite" || p.Summary == "" {
		return fmt.Errorf("invalid prerequisite proposal")
	}
	if hasConflictProposalFields(p) {
		return fmt.Errorf("mixed repair proposal")
	}
	if d.ExpectedRevision.ID == "" || d.ExpectedRevision.Revision == 0 || d.ExpectedRevision.SchemaVersion != 1 || d.ExpectedRevision.ContentDigest == [32]byte{} {
		return fmt.Errorf("prerequisite revision required")
	}
	for _, value := range []string{d.Source, d.After, d.Before, d.Reason, d.Work, d.Result, d.Role, d.Input, d.Output} {
		if value == "" {
			return fmt.Errorf("incomplete prerequisite design")
		}
	}
	return nil
}

func hasConflictProposalFields(p RepairProposal) bool {
	if p.ExpectedRevision != 0 || len(p.MergeBases) != 0 {
		return true
	}
	for _, v := range []string{p.SourceNotification, p.Target, p.Head, p.Implementation, p.EvidenceReference, p.EffectState, p.Rationale} {
		if v != "" {
			return true
		}
	}
	return false
}
