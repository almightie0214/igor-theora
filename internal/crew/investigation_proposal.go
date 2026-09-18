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
	Prerequisite    *InvestigationPrerequisite `json:",omitempty"`
	Conflict        *InvestigationConflict     `json:",omitempty"`
}

type InvestigationPrerequisite struct {
	Reason, Work, Result, Role, Input, Output string
}

type InvestigationConflict struct {
	Action RepairAction
}

type InvestigationResumeCondition struct {
	Input  string
	Digest [32]byte
}

func validateInvestigationProposal(p RepairProposal) error {
	if p.Contract != OutputRepairProposal || p.Investigation == nil {
		return fmt.Errorf("investigation requires one repair proposal")
	}
	if p.Action != "continue_work" && p.Action != "observe" && p.Action != RepairUserDecision {
		return fmt.Errorf("unsupported investigation action")
	}
	m := p.Investigation
	if err := validateInvestigationTextFields(p.Summary, m); err != nil {
		return err
	}
	if m.Prerequisite != nil && m.Conflict != nil {
		return fmt.Errorf("investigation supports one domain plan")
	}
	if m.Prerequisite != nil {
		if err := validateInvestigationPrerequisite(p.Action, *m.Prerequisite); err != nil {
			return err
		}
	} else if m.Conflict != nil {
		if err := validateInvestigationConflict(p.Action, *m.Conflict); err != nil {
			return err
		}
	} else if err := validateInvestigationResumeCondition(m.ResumeCondition); err != nil {
		return err
	}
	return validateInvestigationReferences(m)
}

func validateInvestigationTextFields(summary string, m *InvestigationProposal) error {
	for _, s := range []string{summary, m.Source, m.Guidance, m.ExpectedRevision.ID} {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("investigation fields must not be blank")
		}
	}
	return nil
}

func validateInvestigationPrerequisite(action RepairAction, p InvestigationPrerequisite) error {
	if action != "continue_work" {
		return fmt.Errorf("prerequisite investigation requires continue_work")
	}
	for _, s := range []string{p.Reason, p.Work, p.Result, p.Role, p.Input, p.Output} {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("prerequisite plan fields must not be blank")
		}
	}
	return nil
}

func validateInvestigationConflict(action RepairAction, c InvestigationConflict) error {
	if action != "continue_work" {
		return fmt.Errorf("conflict investigation requires continue_work")
	}
	switch c.Action {
	case RepairReprepare, RepairOriginalImplementer, RepairIsolatedFixer:
		return nil
	default:
		return fmt.Errorf("unsupported conflict investigation action")
	}
}

func validateInvestigationResumeCondition(c InvestigationResumeCondition) error {
	if strings.TrimSpace(c.Input) == "" || c.Digest == [32]byte{} {
		return fmt.Errorf("investigation resume condition required")
	}
	return nil
}

func validateInvestigationReferences(m *InvestigationProposal) error {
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
