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

func validateWorkStop(o *LoopOutput, contract string) error {
	if o.Verdict != "" || o.Findings != nil || o.Reference != "" || len(o.Dispositions) != 0 || len(o.Submission) != 0 {
		return invalidSubmission("$", "summary and stop only", "a stop cannot also claim a successful Role result")
	}
	stop := o.Stop
	if stop.Completed == nil {
		return invalidSubmission("$.stop.completed", "array, empty when no work completed", "completed must be reported explicitly")
	}
	for _, field := range []struct{ path, value string }{
		{"$.stop.reason", stop.Reason}, {"$.stop.resume_condition", stop.ResumeCondition}, {"$.stop.next_action", stop.NextAction},
	} {
		if strings.TrimSpace(field.value) == "" {
			return invalidSubmission(field.path, "non-empty string", "stop field is required")
		}
	}
	for _, field := range []struct {
		path   string
		values []string
	}{{"$.stop.remaining", stop.Remaining}, {"$.stop.evidence", stop.Evidence}} {
		if len(field.values) == 0 {
			return invalidSubmission(field.path, "one or more non-empty entries", "stop must preserve unfinished work and evidence")
		}
		for _, value := range field.values {
			if strings.TrimSpace(value) == "" {
				return invalidSubmission(field.path, "non-empty entries", "stop entries cannot be blank")
			}
		}
	}
	for _, value := range stop.Completed {
		if strings.TrimSpace(value) == "" {
			return invalidSubmission("$.stop.completed", "non-empty entries", "completed entries cannot be blank")
		}
	}
	if stop.MissingPrerequisite != nil {
		if contract != "implementation_result" {
			return invalidSubmission("$.stop.missing_prerequisite", "absent for this Role", "only implementation work can report the existing prerequisite domain evidence")
		}
		if err := validateMissingPrerequisite(stop.MissingPrerequisite); err != nil {
			return err
		}
	}
	return nil
}
