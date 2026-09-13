package studio

import (
	"encoding/json"
	"strings"
)

type LoopTool struct {
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"`
	Content string `json:"content,omitempty"`
	Source  string `json:"source,omitempty"`
	Offset  int    `json:"offset,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

// LoopOutput is a submission, not an accepted Flow Artifact.
type LoopOutput struct {
	Blocked      *MissingPrerequisiteReport `json:"blocked,omitempty"`
	Contract     string                     `json:"contract"`
	Summary      string                     `json:"summary"`
	Verdict      string                     `json:"verdict,omitempty"`
	Findings     []string                   `json:"findings,omitzero"`
	Reference    string                     `json:"reference,omitempty"`
	Dispositions []FindingDisposition       `json:"dispositions,omitempty"`
	Submission   json.RawMessage            `json:"submission,omitempty"`
}
type LoopProgressReport struct {
	State      string   `json:"state"`
	Facts      []string `json:"facts"`
	NextAction string   `json:"next_action"`
}

func validateLoopOutput(o *LoopOutput, contract string) error {
	if o.Contract != contract || strings.TrimSpace(o.Summary) == "" {
		return ErrConflict
	}
	if o.Blocked != nil && contract != "implementation_result" {
		return ErrConflict
	}
	if contract != "repair_proposal" && len(o.Submission) != 0 {
		return ErrConflict
	}
	switch contract {
	case "repair_proposal":
		if o.Verdict != "" || o.Findings != nil || o.Reference != "" || len(o.Dispositions) != 0 {
			return ErrConflict
		}
		return validateRepairSubmission(o)
	case "findings_and_verdict":
		return validateReviewOutput(o)
	case "implementation_result", "revised_artifact":
		return validateImplementationOutput(o, contract)
	default:
		return ErrConflict
	}
}

func validateImplementationOutput(o *LoopOutput, contract string) error {
	if o.Blocked != nil {
		return validateMissingPrerequisite(o, contract)
	}
	if strings.TrimSpace(o.Reference) == "" || o.Verdict != "" || o.Findings != nil {
		return ErrConflict
	}
	return nil
}

func validateReviewOutput(o *LoopOutput) error {
	if (o.Verdict != "pass" && o.Verdict != "fail") || o.Findings == nil || o.Reference != "" || len(o.Dispositions) != 0 {
		return ErrConflict
	}
	return nil
}
