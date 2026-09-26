package studio

import "strings"

// WorkStop is a Role submission that preserves unfinished work without claiming
// completion. Flow decides what may resume; this report grants no authority.
type WorkStop struct {
	Reason              string                     `json:"reason"`
	Completed           []string                   `json:"completed"`
	Remaining           []string                   `json:"remaining"`
	Evidence            []string                   `json:"evidence"`
	ResumeCondition     string                     `json:"resume_condition"`
	NextAction          string                     `json:"next_action"`
	MissingPrerequisite *MissingPrerequisiteReport `json:"missing_prerequisite,omitempty"`
}

var workStopSchema = []submissionField{
	{"reason", "non-empty string"}, {"completed", "array"}, {"remaining", "non-empty array"},
	{"evidence", "non-empty array"}, {"resume_condition", "non-empty string"}, {"next_action", "non-empty string"},
	{"missing_prerequisite", "missing-prerequisite object"},
}

var missingPrerequisiteSchema = []submissionField{{"Reason", "non-empty string"}, {"Resume", "non-empty string"}}

func validateWorkStop(o *LoopOutput, contract string) error {
	if o.Verdict != "" || o.Findings != nil || o.Reference != "" || len(o.Dispositions) != 0 || len(o.Submission) != 0 || len(o.Claims) != 0 || len(o.Unverified) != 0 {
		return invalidSubmission("$", "summary and stop only", "a stop cannot also claim a successful Role result")
	}
	stop := o.Stop
	if stop.Completed == nil {
		return invalidSubmission("$.stop.completed", "array, empty when no work completed", "completed must be reported explicitly")
	}
	if err := validateWorkStopScalars(stop); err != nil {
		return err
	}
	if err := validateWorkStopList("$.stop.remaining", stop.Remaining, true); err != nil {
		return err
	}
	if err := validateWorkStopList("$.stop.evidence", stop.Evidence, true); err != nil {
		return err
	}
	if err := validateWorkStopList("$.stop.completed", stop.Completed, false); err != nil {
		return err
	}
	return validateWorkStopPrerequisite(stop.MissingPrerequisite, contract)
}

func validateWorkStopScalars(stop *WorkStop) error {
	for _, field := range []struct{ path, value string }{
		{"$.stop.reason", stop.Reason}, {"$.stop.resume_condition", stop.ResumeCondition}, {"$.stop.next_action", stop.NextAction},
	} {
		if strings.TrimSpace(field.value) == "" {
			return invalidSubmission(field.path, "non-empty string", "stop field is required")
		}
	}
	return nil
}

func validateWorkStopList(path string, values []string, required bool) error {
	if required && len(values) == 0 {
		return invalidSubmission(path, "one or more non-empty entries", "stop must preserve unfinished work and evidence")
	}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			message := "stop entries cannot be blank"
			if !required {
				message = "completed entries cannot be blank"
			}
			return invalidSubmission(path, "non-empty entries", message)
		}
	}
	return nil
}

func validateWorkStopPrerequisite(report *MissingPrerequisiteReport, contract string) error {
	if report == nil {
		return nil
	}
	if contract != "implementation_result" {
		return invalidSubmission("$.stop.missing_prerequisite", "absent for this Role", "only implementation work can report the existing prerequisite domain evidence")
	}
	return validateMissingPrerequisite(report)
}
