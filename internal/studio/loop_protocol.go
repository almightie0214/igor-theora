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
	Stop         *WorkStop            `json:"stop,omitempty"`
	Contract     string               `json:"contract"`
	Summary      string               `json:"summary"`
	Verdict      string               `json:"verdict,omitempty"`
	Findings     []string             `json:"findings,omitzero"`
	Reference    string               `json:"reference,omitempty"`
	Dispositions []FindingDisposition `json:"dispositions,omitempty"`
	Submission   json.RawMessage      `json:"submission,omitempty"`
}
type LoopProgressReport struct {
	State      string   `json:"state"`
	Facts      []string `json:"facts"`
	NextAction string   `json:"next_action"`
}

func validateLoopOutput(o *LoopOutput, contract string) error {
	if o.Contract != contract {
		return invalidSubmission("$.contract", contract, "contract does not match the admitted Role")
	}
	if strings.TrimSpace(o.Summary) == "" {
		return invalidSubmission("$.summary", "non-empty string", "summary is required")
	}
	if o.Stop != nil {
		return validateWorkStop(o, contract)
	}
	if contract != "repair_proposal" && len(o.Submission) != 0 {
		return invalidSubmission("$.submission", "absent", "submission belongs only to repair proposals")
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
	if strings.TrimSpace(o.Reference) == "" || o.Verdict != "" || o.Findings != nil {
		return invalidSubmission("$", "summary and non-empty reference", "implementation completion fields are incomplete or mixed with review fields")
	}
	return nil
}

func validateReviewOutput(o *LoopOutput) error {
	if (o.Verdict != "pass" && o.Verdict != "fail") || o.Findings == nil || o.Reference != "" || len(o.Dispositions) != 0 {
		return invalidSubmission("$", "verdict pass/fail and findings array", "review completion fields are incomplete or mixed with another Role")
	}
	if o.Verdict == "pass" && len(o.Findings) != 0 {
		return invalidSubmission("$.findings", "empty array when verdict is pass", "pass cannot retain findings")
	}
	if o.Verdict == "fail" && len(o.Findings) == 0 {
		return invalidSubmission("$.findings", "one or more findings when verdict is fail", "fail requires findings")
	}
	return nil
}
