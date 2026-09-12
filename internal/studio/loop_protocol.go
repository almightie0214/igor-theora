package studio

import (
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
	Contract     string               `json:"contract"`
	Summary      string               `json:"summary"`
	Verdict      string               `json:"verdict,omitempty"`
	Findings     []string             `json:"findings,omitzero"`
	Reference    string               `json:"reference,omitempty"`
	Dispositions []FindingDisposition `json:"dispositions,omitempty"`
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
	switch contract {
	case "findings_and_verdict":
		if (o.Verdict != "pass" && o.Verdict != "fail") || o.Findings == nil || o.Reference != "" || len(o.Dispositions) != 0 {
			return ErrConflict
		}
	case "implementation_result", "revised_artifact":
		if strings.TrimSpace(o.Reference) == "" || o.Verdict != "" || o.Findings != nil {
			return ErrConflict
		}
	default:
		return ErrConflict
	}
	return nil
}
