package studio

import (
	"encoding/json"
	"fmt"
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
	SubmittedPaths      []string                    `json:"submitted_paths,omitzero"`
	ExcludedInventory   *ExcludedInventory          `json:"excluded_inventory,omitempty"`
	Stop                *WorkStop                   `json:"stop,omitempty"`
	Contract            string                      `json:"contract"`
	Summary             string                      `json:"summary"`
	Verdict             string                      `json:"verdict,omitempty"`
	Findings            []string                    `json:"findings,omitzero"`
	Reference           string                      `json:"reference,omitempty"`
	Dispositions        []FindingDisposition        `json:"dispositions,omitempty"`
	Submission          json.RawMessage             `json:"submission,omitempty"`
	LearningCandidates  []LearningCandidate         `json:"learning_candidates,omitempty"`
	LearningUseRefs     []string                    `json:"learning_use_refs,omitempty"`
	LearningDiagnostics []LearningSidecarDiagnostic `json:"learning_diagnostics,omitempty"`
	LearningDecisions   []LearningReviewDecision    `json:"learning_decisions,omitempty"`
	Claims              []HandoffClaim              `json:"claims,omitempty"`
	Unverified          []string                    `json:"unverified,omitempty"`
	HandoffDiagnostics  []HandoffDiagnostic         `json:"handoff_diagnostics,omitempty"`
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
	if err := validateOutputScopeRole(o, contract); err != nil {
		return err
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

func validateOutputScopeRole(o *LoopOutput, contract string) error {
	if o.SubmittedPaths == nil && o.ExcludedInventory == nil {
		return nil
	}
	if o.Stop != nil || (contract != "implementation_result" && contract != "revised_artifact") {
		return invalidSubmission("$", "implementation scope only on successful implementation output", "stopped work and other Roles do not submit implementation scope")
	}
	return nil
}

func validateImplementationOutput(o *LoopOutput, contract string) error {
	if o.Reference != "" || o.Verdict != "" || o.Findings != nil {
		return invalidSubmission("$", "summary without owner-issued reference", "implementation completion fields are mixed with review or finalization fields")
	}
	if o.SubmittedPaths == nil {
		return invalidSubmission("$.submitted_paths", "explicit source paths, including required new files (empty array for no changes)", "successful implementation requires submitted paths; inspect normal private Git status")
	}
	return nil
}

func validateReviewOutput(o *LoopOutput) error {
	if (o.Verdict != "pass" && o.Verdict != "fail") || o.Findings == nil || o.Reference != "" || len(o.Dispositions) != 0 || len(o.Claims) != 0 || len(o.Unverified) != 0 {
		return invalidSubmission("$", "verdict pass/fail and findings array", "review completion fields are incomplete or mixed with another Role")
	}
	if o.Verdict == "pass" && len(o.Findings) != 0 {
		return invalidSubmission("$.findings", "empty array when verdict is pass", "pass cannot retain findings")
	}
	if o.Verdict == "fail" && len(o.Findings) == 0 {
		return invalidSubmission("$.findings", "one or more findings when verdict is fail", "fail requires findings")
	}
	seen := make(map[string]bool, len(o.Findings))
	for i, raw := range o.Findings {
		path := fmt.Sprintf("$.findings[%d]", i)
		finding, err := validateReviewFinding(raw, path)
		if err != nil {
			return err
		}
		if seen[finding.ID] {
			return invalidSubmission(path+".ID", "a unique non-empty finding ID", "finding ID is duplicated")
		}
		seen[finding.ID] = true
	}
	return validateLearningReviewDecisions(o.LearningDecisions)
}

type reviewFindingSubmission struct {
	ID        string
	Severity  string
	Path      string
	StartLine int
	EndLine   int
	Summary   string
	Detail    string
}

var reviewFindingSchema = []submissionField{
	{"ID", "non-empty string"}, {"Severity", "P0, P1, P2, or P3"},
	{"Path", "repository-relative source path"}, {"StartLine", "positive integer"},
	{"EndLine", "integer not less than StartLine"}, {"Summary", "non-empty string"},
	{"Detail", "non-empty string"},
}

func validateReviewFinding(raw, path string) (reviewFindingSubmission, error) {
	var fields map[string]json.RawMessage
	if len(raw) > 1<<20 || strictNativeJSON([]byte(raw), &fields) != nil {
		return reviewFindingSubmission{}, invalidSubmission(path, "a JSON-encoded Reviewer finding object", "finding is not a complete unambiguous JSON object")
	}
	if err := validateSubmissionFields(fields, path, reviewFindingSchema); err != nil {
		return reviewFindingSubmission{}, err
	}
	var finding reviewFindingSubmission
	if err := json.Unmarshal([]byte(raw), &finding); err != nil {
		return finding, submissionTypeError(err, path)
	}
	if strings.TrimSpace(finding.ID) == "" {
		return finding, invalidSubmission(path+".ID", "non-empty string", "finding ID is required")
	}
	if finding.Severity != "P0" && finding.Severity != "P1" && finding.Severity != "P2" && finding.Severity != "P3" {
		return finding, invalidSubmission(path+".Severity", "P0, P1, P2, or P3", "unsupported finding severity")
	}
	if !validReviewSubmissionPath(finding.Path) {
		return finding, invalidSubmission(path+".Path", "repository-relative path without empty, dot, parent, or .git segments", "invalid finding source path")
	}
	if finding.StartLine < 1 {
		return finding, invalidSubmission(path+".StartLine", "positive integer", "finding start line is invalid")
	}
	if finding.EndLine < finding.StartLine {
		return finding, invalidSubmission(path+".EndLine", "integer not less than StartLine", "finding end line is invalid")
	}
	if strings.TrimSpace(finding.Summary) == "" || strings.TrimSpace(finding.Detail) == "" {
		return finding, invalidSubmission(path, "non-empty Summary and Detail", "finding explanation is incomplete")
	}
	return finding, nil
}

func validReviewSubmissionPath(path string) bool {
	if strings.ContainsAny(path, "\\:\x00\r\n") || strings.HasPrefix(path, "/") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}
