package crew

import (
	"fmt"
	"strings"
)

// InvestigationProposal is advice; owners validate its evidence and authority.
type InvestigationProposal struct {
	Source           string
	ResultDigest     [32]byte
	ExpectedRevision struct {
		ID            string
		Revision      uint64
		ContentDigest [32]byte
	}
	Guidance        string
	ResumeCondition InvestigationResumeCondition
	Evidence        []string
}

type InvestigationResumeCondition struct {
	Input  string
	Digest [32]byte
}

func validateInvestigationProposal(p RepairProposal) error {
	if p.Contract != OutputRepairProposal || p.Prerequisite != nil || p.Investigation == nil {
		return fmt.Errorf("investigation requires one repair proposal")
	}
	if p.Action != "continue_work" && p.Action != "observe" && p.Action != RepairUserDecision {
		return fmt.Errorf("unsupported investigation action")
	}
	m := p.Investigation
	for _, s := range []string{p.Summary, m.Source, m.Guidance, m.ResumeCondition.Input, m.ExpectedRevision.ID} {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("investigation fields must not be blank")
		}
	}
	return validateInvestigationReferences(m)
}

func validateInvestigationReferences(m *InvestigationProposal) error {
	if m.ResumeCondition.Digest == [32]byte{} {
		return fmt.Errorf("resume condition requires an exact input digest")
	}
	if m.ResultDigest == [32]byte{} || m.ExpectedRevision.Revision == 0 || m.ExpectedRevision.ContentDigest == [32]byte{} || len(m.Evidence) == 0 {
		return fmt.Errorf("investigation requires exact source revision and evidence")
	}
	for _, id := range m.Evidence {
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("investigation evidence must not be blank")
		}
	}
	return nil
}
